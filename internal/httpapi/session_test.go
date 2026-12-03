package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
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
	f.newHousehold(t, "alex")
}

func registration(username string) map[string]string {
	return map[string]string{
		"household_name": "Home", "name": "Alex", "username": username, "password": "long enough pw",
		"currency": "MMK", "timezone": "Asia/Yangon",
	}
}

func TestRegisterSignsIn(t *testing.T) {
	f := newFixture(t)
	b := f.browser(t)
	if resp := post(t, b, f.srv.URL+"/api/v1/register", registration("alex")); resp.StatusCode != http.StatusCreated {
		t.Fatalf("register: %d", resp.StatusCode)
	}
	resp, err := b.Get(f.srv.URL + "/api/v1/me")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var me struct {
		Member    ledger.Member
		Household ledger.Household
	}
	if err := json.NewDecoder(resp.Body).Decode(&me); err != nil {
		t.Fatal(err)
	}
	if me.Member.Username != "alex" || !me.Member.IsAdmin() || me.Household.Currency != "MMK" || me.Household.Timezone != "Asia/Yangon" {
		t.Fatalf("me = %+v", me)
	}
	// The same username again, even from someone else, is refused.
	if resp := post(t, f.browser(t), f.srv.URL+"/api/v1/register", registration("ALEX")); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("taken username: %d, want 400", resp.StatusCode)
	}
}

func TestRegisterRateLimit(t *testing.T) {
	f := newFixture(t)
	b := f.browser(t)
	for i := range 20 {
		if resp := post(t, b, f.srv.URL+"/api/v1/register", registration("x")); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("attempt %d: %d, want 400", i+1, resp.StatusCode)
		}
	}
	if resp := post(t, b, f.srv.URL+"/api/v1/register", registration("alex")); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("after 20 attempts: %d, want 429", resp.StatusCode)
	}
}

// A session token only works as a cookie: there is no Authorization header login.
func TestBearerNotAccepted(t *testing.T) {
	f := newFixture(t)
	token, _ := f.newHousehold(t, "alex")
	req, _ := http.NewRequest("GET", f.srv.URL+"/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bearer: %d, want 401", resp.StatusCode)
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

func TestInviteOverHTTP(t *testing.T) {
	f := newFixture(t)
	admin, householdID := f.newHousehold(t, "alex")
	var inv struct{ Code string }
	if status := f.call(t, "POST", "/api/v1/invites", admin, nil, &inv); status != http.StatusCreated || inv.Code == "" {
		t.Fatalf("invite: %d %+v", status, inv)
	}
	b := f.browser(t)
	resp := post(t, b, f.srv.URL+"/api/v1/join", map[string]string{
		"invite_code": inv.Code, "name": "Sam", "username": "sam", "password": "long enough pw",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("join: %d", resp.StatusCode)
	}
	if status := get(t, b, f.srv.URL+"/api/v1/me"); status != http.StatusOK {
		t.Fatalf("after joining: %d", status)
	}
	sam, err := f.svc.MemberByUsername(t.Context(), "sam")
	if err != nil || sam.HouseholdID != householdID {
		t.Fatalf("sam = %+v, %v", sam, err)
	}
	if resp := post(t, b, f.srv.URL+"/api/v1/invites", nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("member inviting: %d, want 403", resp.StatusCode)
	}
}
