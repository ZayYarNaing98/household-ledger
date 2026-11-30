package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ZayYarNaing98/household-ledger/internal/httpapi"
	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
	"github.com/ZayYarNaing98/household-ledger/internal/store"
	"github.com/ZayYarNaing98/household-ledger/internal/store/sqlite"
)

// browser is an HTTP client that keeps cookies, like a browser tab.
func (f *fixture) browser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

func post(t *testing.T, c *http.Client, url string, body any, header ...string) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func get(t *testing.T, c *http.Client, url string) int {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// newLogin creates a household whose admin signs in as alex.
func (f *fixture) newLogin(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	_, admin, _, err := f.svc.CreateHousehold(ctx, ledger.NewHousehold{Name: "Home", AdminName: "Alex"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetCredentials(ctx, admin.ID, "alex", "long enough pw"); err != nil {
		t.Fatal(err)
	}
}

func TestCookieLoginFlow(t *testing.T) {
	f := newFixture(t)
	f.newLogin(t)
	b := f.browser(t)

	if status := get(t, b, f.srv.URL+"/api/v1/me"); status != http.StatusUnauthorized {
		t.Fatalf("before login: %d", status)
	}
	resp := post(t, b, f.srv.URL+"/api/v1/login", map[string]string{"username": "alex", "password": "long enough pw"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	cookie := resp.Header.Get("Set-Cookie")
	for _, want := range []string{"hl_session=hls_", "HttpOnly", "SameSite=Lax"} {
		if !strings.Contains(cookie, want) {
			t.Errorf("cookie %q missing %q", cookie, want)
		}
	}
	if status := get(t, b, f.srv.URL+"/api/v1/me"); status != http.StatusOK {
		t.Fatalf("after login: %d", status)
	}

	if resp := post(t, b, f.srv.URL+"/api/v1/logout", nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout: %d", resp.StatusCode)
	}
	if status := get(t, b, f.srv.URL+"/api/v1/me"); status != http.StatusUnauthorized {
		t.Fatalf("after logout: %d", status)
	}
}

func TestWrongPasswordAndRateLimit(t *testing.T) {
	f := newFixture(t)
	f.newLogin(t)
	b := f.browser(t)

	for i := range 5 {
		resp := post(t, b, f.srv.URL+"/api/v1/login", map[string]string{"username": "alex", "password": "nope nope nope"})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i+1, resp.StatusCode)
		}
	}
	// Even the right password is refused once the username is locked out.
	resp := post(t, b, f.srv.URL+"/api/v1/login", map[string]string{"username": "alex", "password": "long enough pw"})
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("after 5 failures: %d, want 429", resp.StatusCode)
	}
}

func TestCrossSiteRequestsRejected(t *testing.T) {
	f := newFixture(t)
	f.newLogin(t)
	b := f.browser(t)
	post(t, b, f.srv.URL+"/api/v1/login", map[string]string{"username": "alex", "password": "long enough pw"})

	// A page on another site making the signed-in browser POST here.
	resp := post(t, b, f.srv.URL+"/api/v1/undo", nil, "Sec-Fetch-Site", "cross-site", "Origin", "https://evil.example")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site POST: %d, want 403", resp.StatusCode)
	}
	// The same request from the app's own page is allowed through (404: nothing to undo).
	resp = post(t, b, f.srv.URL+"/api/v1/undo", nil, "Sec-Fetch-Site", "same-origin")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("same-origin POST: %d, want 404", resp.StatusCode)
	}
}

func TestChangePasswordOverHTTP(t *testing.T) {
	f := newFixture(t)
	f.newLogin(t)
	b := f.browser(t)
	post(t, b, f.srv.URL+"/api/v1/login", map[string]string{"username": "alex", "password": "long enough pw"})

	resp := post(t, b, f.srv.URL+"/api/v1/password", map[string]string{"current_password": "wrong one!!", "new_password": "brand new password"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("wrong current: %d", resp.StatusCode)
	}
	resp = post(t, b, f.srv.URL+"/api/v1/password", map[string]string{"current_password": "long enough pw", "new_password": "brand new password"})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("change: %d", resp.StatusCode)
	}
	// This browser got a fresh cookie and stays signed in.
	if status := get(t, b, f.srv.URL+"/api/v1/me"); status != http.StatusOK {
		t.Fatalf("after change: %d", status)
	}
}

// Discord's servers POST without browser headers; the cross-site check
// must let that through to the Discord handler.
func TestDiscordWebhookReachable(t *testing.T) {
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := ledger.NewService(store.New(db))
	called := false
	discord := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true })
	srv := httptest.NewServer(httpapi.New(svc, slog.New(slog.NewTextHandler(io.Discard, nil)), httpapi.Options{Discord: discord}))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/webhooks/discord", "application/json", strings.NewReader(`{"type":1}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !called || resp.StatusCode != http.StatusOK {
		t.Fatalf("called=%v status=%d", called, resp.StatusCode)
	}
}
