package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ZayYarNaing98/household-ledger/internal/httpapi"
	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
	"github.com/ZayYarNaing98/household-ledger/internal/store"
	"github.com/ZayYarNaing98/household-ledger/internal/store/storetest"
	"github.com/ZayYarNaing98/household-ledger/web"
)

type fixture struct {
	srv *httptest.Server
	svc *ledger.Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	svc := ledger.NewService(store.New(storetest.Open(t)))
	srv := httptest.NewServer(httpapi.New(svc, slog.New(slog.NewTextHandler(io.Discard, nil)), httpapi.Options{UI: web.FS}))
	t.Cleanup(srv.Close)
	return &fixture{srv: srv, svc: svc}
}

// newHousehold creates a household whose admin signs in as username. It
// returns the admin's session token and the household ID.
func (f *fixture) newHousehold(t *testing.T, username string) (token, householdID string) {
	t.Helper()
	sess, err := f.svc.Register(context.Background(), ledger.NewHousehold{
		HouseholdName: "Home", Name: "Alex", Username: username, Password: "long enough pw",
	})
	if err != nil {
		t.Fatal(err)
	}
	return sess.Token, sess.Member.HouseholdID
}

// call sends a request and decodes the JSON response into out (if non-nil).
func (f *fixture) call(t *testing.T, method, path, token string, body any, out any) int {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, f.srv.URL+path, r)
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "hl_session", Value: token})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: decode: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

func (f *fixture) foodID(t *testing.T, token string) string {
	t.Helper()
	var res struct{ Categories []ledger.Category }
	f.call(t, "GET", "/api/v1/categories", token, nil, &res)
	for _, c := range res.Categories {
		if c.Name == "Food" {
			return c.ID
		}
	}
	t.Fatal("no Food category")
	return ""
}

func TestCreateListSummarise(t *testing.T) {
	f := newFixture(t)
	token, _ := f.newHousehold(t, "alex")
	food := f.foodID(t, token)

	var tx ledger.Transaction
	status := f.call(t, "POST", "/api/v1/transactions", token,
		map[string]any{"amount": 4500, "category_id": food, "note": "Lunch", "occurred_on": "2026-11-30"}, &tx)
	if status != http.StatusCreated || tx.Kind != ledger.KindExpense || tx.Amount != 4500 {
		t.Fatalf("create: status %d, tx %+v", status, tx)
	}

	var list struct{ Transactions []ledger.Transaction }
	if status := f.call(t, "GET", "/api/v1/transactions?month=2026-11", token, nil, &list); status != 200 || len(list.Transactions) != 1 {
		t.Fatalf("list: status %d, %d transactions", status, len(list.Transactions))
	}

	var sum ledger.Summary
	f.call(t, "GET", "/api/v1/summary?period=month&date=2026-11", token, nil, &sum)
	if sum.Expense != 4500 || sum.Balance != -4500 {
		t.Fatalf("summary = %+v", sum)
	}

	var deleted ledger.Transaction
	if status := f.call(t, "DELETE", "/api/v1/transactions/"+tx.ID, token, nil, &deleted); status != 200 || deleted.DeletedAt == nil {
		t.Fatalf("delete: status %d, %+v", status, deleted)
	}
	if status := f.call(t, "POST", "/api/v1/transactions/"+tx.ID+"/restore", token, nil, nil); status != 200 {
		t.Fatalf("restore: status %d", status)
	}
}

func TestAuthRequired(t *testing.T) {
	f := newFixture(t)
	for _, token := range []string{"", "hls_not-a-real-token", "garbage"} {
		if status := f.call(t, "GET", "/api/v1/transactions", token, nil, nil); status != http.StatusUnauthorized {
			t.Errorf("token %q: status %d, want 401", token, status)
		}
	}
	if status := f.call(t, "GET", "/healthz", "", nil, nil); status != 200 {
		t.Errorf("healthz: status %d", status)
	}
}

// TestHouseholdIsolation: nothing in one household is visible to or
// changeable by another, and the answer is always 404.
func TestHouseholdIsolation(t *testing.T) {
	f := newFixture(t)
	ownerToken, _ := f.newHousehold(t, "alex")
	otherToken, _ := f.newHousehold(t, "robin")
	food := f.foodID(t, ownerToken)

	var tx ledger.Transaction
	f.call(t, "POST", "/api/v1/transactions", ownerToken, map[string]any{"amount": 100, "category_id": food}, &tx)

	checks := []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/v1/transactions/" + tx.ID, nil},
		{"PATCH", "/api/v1/transactions/" + tx.ID, map[string]any{"amount": 1}},
		{"DELETE", "/api/v1/transactions/" + tx.ID, nil},
		{"POST", "/api/v1/transactions/" + tx.ID + "/restore", nil},
	}
	for _, c := range checks {
		if status := f.call(t, c.method, c.path, otherToken, c.body, nil); status != http.StatusNotFound {
			t.Errorf("%s %s from other household: status %d, want 404", c.method, c.path, status)
		}
	}

	var list struct{ Transactions []ledger.Transaction }
	f.call(t, "GET", "/api/v1/transactions", otherToken, nil, &list)
	if len(list.Transactions) != 0 {
		t.Errorf("other household sees %d transactions", len(list.Transactions))
	}
	// Using the owner's category ID from the other household must fail validation.
	if status := f.call(t, "POST", "/api/v1/transactions", otherToken,
		map[string]any{"amount": 100, "category_id": food}, nil); status != http.StatusBadRequest {
		t.Errorf("foreign category: status %d, want 400", status)
	}
}

func TestMemberCannotDeleteOthersEntry(t *testing.T) {
	f := newFixture(t)
	adminToken, householdID := f.newHousehold(t, "alex")
	ctx := context.Background()
	if _, err := f.svc.AddMember(ctx, ledger.NewMember{
		HouseholdID: householdID, Name: "Sam", Username: "sam", Password: "long enough pw",
	}); err != nil {
		t.Fatal(err)
	}
	sam, err := f.svc.Login(ctx, "sam", "long enough pw")
	if err != nil {
		t.Fatal(err)
	}
	food := f.foodID(t, adminToken)

	var tx ledger.Transaction
	f.call(t, "POST", "/api/v1/transactions", adminToken, map[string]any{"amount": 100, "category_id": food}, &tx)

	if status := f.call(t, "DELETE", "/api/v1/transactions/"+tx.ID, sam.Token, nil, nil); status != http.StatusForbidden {
		t.Fatalf("member deleting admin's entry: status %d, want 403", status)
	}
}

func TestValidationErrorShape(t *testing.T) {
	f := newFixture(t)
	token, _ := f.newHousehold(t, "alex")
	food := f.foodID(t, token)

	var body struct {
		Error struct{ Code, Message, Field string }
	}
	status := f.call(t, "POST", "/api/v1/transactions", token, map[string]any{"amount": 0, "category_id": food}, &body)
	if status != http.StatusBadRequest || body.Error.Code != "validation" || body.Error.Field != "amount" {
		t.Fatalf("status %d, body %+v", status, body)
	}
	status = f.call(t, "POST", "/api/v1/transactions", token, map[string]any{"amount": 1, "category_id": food, "colour": "red"}, &body)
	if status != http.StatusBadRequest || body.Error.Field != "body" {
		t.Fatalf("unknown field: status %d, body %+v", status, body)
	}
}

func TestServesUI(t *testing.T) {
	f := newFixture(t)
	resp, err := http.Get(f.srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !bytes.Contains(body, []byte("<title>Household Ledger</title>")) {
		t.Fatalf("GET /: status %d", resp.StatusCode)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); csp == "" {
		t.Error("missing Content-Security-Policy")
	}
	for _, path := range []string{"/app.js", "/app.css", "/icon.svg"} {
		r, err := http.Get(f.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Errorf("GET %s: status %d", path, r.StatusCode)
		}
	}
	// Unknown API paths stay JSON, not the UI.
	var body2 struct{ Error struct{ Code string } }
	if status := f.call(t, "GET", "/api/v1/nope", "", nil, &body2); status != 404 || body2.Error.Code != "not_found" {
		t.Errorf("unknown api path: status %d, %+v", status, body2)
	}
}
