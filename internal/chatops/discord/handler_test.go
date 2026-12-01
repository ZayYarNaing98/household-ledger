package discord

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ZayYarNaing98/household-ledger/internal/chatops"
	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
	"github.com/ZayYarNaing98/household-ledger/internal/store"
	"github.com/ZayYarNaing98/household-ledger/internal/store/sqlite"
	"github.com/ZayYarNaing98/household-ledger/migrations"
)

type fixture struct {
	t    *testing.T
	h    *Handler
	svc  *ledger.Service
	priv ed25519.PrivateKey
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := store.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	svc := ledger.NewService(store.New(db))
	pub, priv, _ := ed25519.GenerateKey(nil)
	h, err := NewHandler(chatops.New(svc), hex.EncodeToString(pub), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, h: h, svc: svc, priv: priv}
}

// linkedMember creates a household and links its admin to discordID.
func (f *fixture) linkedMember(discordID string) ledger.Member {
	f.t.Helper()
	ctx := context.Background()
	_, admin, _, err := f.svc.CreateHousehold(ctx, ledger.NewHousehold{Name: "Home", AdminName: "Alex"})
	if err != nil {
		f.t.Fatal(err)
	}
	code, _, err := f.svc.NewDiscordLinkCode(ctx, admin)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.LinkDiscord(ctx, code, discordID); err != nil {
		f.t.Fatal(err)
	}
	return admin
}

// send signs and posts an interaction, returning the status and decoded body.
func (f *fixture) send(body map[string]any) (int, map[string]any) {
	f.t.Helper()
	raw, _ := json.Marshal(body)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	sig := ed25519.Sign(f.priv, append([]byte(ts), raw...))
	req := httptest.NewRequest("POST", "/webhooks/discord", bytes.NewReader(raw))
	req.Header.Set("X-Signature-Ed25519", hex.EncodeToString(sig))
	req.Header.Set("X-Signature-Timestamp", ts)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func command(user, name string, opts map[string]string) map[string]any {
	var options []map[string]any
	for k, v := range opts {
		options = append(options, map[string]any{"name": k, "type": 3, "value": v})
	}
	return map[string]any{"type": 2, "member": map[string]any{"user": map[string]any{"id": user}},
		"data": map[string]any{"name": name, "options": options}}
}

func click(user, customID string) map[string]any {
	return map[string]any{"type": 3, "member": map[string]any{"user": map[string]any{"id": user}},
		"data": map[string]any{"custom_id": customID, "component_type": 2}}
}

// embedOf returns the first embed's title and description.
func embedOf(t *testing.T, resp map[string]any) (title, desc string, flags float64) {
	t.Helper()
	data, _ := resp["data"].(map[string]any)
	embeds, _ := data["embeds"].([]any)
	if len(embeds) == 0 {
		t.Fatalf("no embed in %v", resp)
	}
	e := embeds[0].(map[string]any)
	title, _ = e["title"].(string)
	desc, _ = e["description"].(string)
	flags, _ = data["flags"].(float64)
	return title, desc, flags
}

func TestPingAndSignatures(t *testing.T) {
	f := newFixture(t)
	if code, out := f.send(map[string]any{"type": 1}); code != 200 || out["type"] != float64(1) {
		t.Fatalf("ping: %d %v", code, out)
	}

	raw := []byte(`{"type":1}`)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	_, otherKey, _ := ed25519.GenerateKey(nil)
	for name, set := range map[string]func(r *http.Request){
		"no signature": func(r *http.Request) {},
		"wrong key": func(r *http.Request) {
			r.Header.Set("X-Signature-Ed25519", hex.EncodeToString(ed25519.Sign(otherKey, append([]byte(ts), raw...))))
			r.Header.Set("X-Signature-Timestamp", ts)
		},
		"stale timestamp": func(r *http.Request) {
			old := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
			r.Header.Set("X-Signature-Ed25519", hex.EncodeToString(ed25519.Sign(f.priv, append([]byte(old), raw...))))
			r.Header.Set("X-Signature-Timestamp", old)
		},
	} {
		req := httptest.NewRequest("POST", "/webhooks/discord", bytes.NewReader(raw))
		set(req)
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, rec.Code)
		}
	}
}

func TestLinkFlow(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, admin, _, _ := f.svc.CreateHousehold(ctx, ledger.NewHousehold{Name: "Home", AdminName: "Alex"})

	_, out := f.send(command("u1", "today", nil))
	if title, _, flags := embedOf(t, out); title != "Link your account first" || flags != flagEphemeral {
		t.Fatalf("unlinked: %q flags=%v", title, flags)
	}

	code, _, _ := f.svc.NewDiscordLinkCode(ctx, admin)
	_, out = f.send(command("u1", "link", map[string]string{"code": strings.ToLower(code)}))
	if title, _, _ := embedOf(t, out); title != "Linked" {
		t.Fatalf("link: %q", title)
	}
	// A code works once.
	_, out = f.send(command("u2", "link", map[string]string{"code": code}))
	if title, _, _ := embedOf(t, out); title != "That code didn't work" {
		t.Fatalf("reused code: %q", title)
	}
	_, out = f.send(command("u1", "today", nil))
	if title, _, _ := embedOf(t, out); !strings.HasPrefix(title, "Today") {
		t.Fatalf("after link: %q", title)
	}
}

func TestAddDirectAndWithForm(t *testing.T) {
	f := newFixture(t)
	f.linkedMember("u1")

	_, out := f.send(command("u1", "add", map[string]string{"amount": "12.5", "category": "food", "note": "Lunch @everyone"}))
	title, desc, flags := embedOf(t, out)
	if out["type"] != float64(respMessage) || title != "Saved −$12.50 · Food" || flags != 0 {
		t.Fatalf("add: type=%v %q flags=%v", out["type"], title, flags)
	}
	if !strings.Contains(desc, "Lunch") {
		t.Errorf("desc %q", desc)
	}
	mentions := out["data"].(map[string]any)["allowed_mentions"].(map[string]any)["parse"].([]any)
	if len(mentions) != 0 {
		t.Errorf("notes must not ping anyone; allowed_mentions.parse = %v", mentions)
	}

	// Missing amount opens the form.
	_, out = f.send(command("u1", "add", map[string]string{"type": "income"}))
	if out["type"] != float64(respModal) || out["data"].(map[string]any)["custom_id"] != "add:income" {
		t.Fatalf("expected income modal, got %v", out)
	}

	// Submitting the form saves it (newer label layout).
	submit := map[string]any{"type": 5, "member": map[string]any{"user": map[string]any{"id": "u1"}},
		"data": map[string]any{"custom_id": "add:income", "components": []any{
			map[string]any{"type": 18, "component": map[string]any{"type": 4, "custom_id": "amount", "value": "3500"}},
			map[string]any{"type": 1, "components": []any{map[string]any{"type": 4, "custom_id": "category", "value": "Salary"}}},
		}}}
	_, out = f.send(submit)
	if title, _, _ := embedOf(t, out); title != "Saved +$3,500.00 · Salary" {
		t.Fatalf("modal submit: %q", title)
	}

	// Bad input explains itself, privately.
	_, out = f.send(command("u1", "add", map[string]string{"amount": "abc", "category": "Food"}))
	if title, desc, flags := embedOf(t, out); title != "Couldn't do that" || flags != flagEphemeral || !strings.Contains(desc, "12.50") {
		t.Fatalf("bad amount: %q %q flags=%v", title, desc, flags)
	}
}

func TestAutocompleteCategories(t *testing.T) {
	f := newFixture(t)
	f.linkedMember("u1")
	req := map[string]any{"type": 4, "member": map[string]any{"user": map[string]any{"id": "u1"}},
		"data": map[string]any{"name": "add", "options": []any{
			map[string]any{"name": "category", "type": 3, "value": "o", "focused": true},
		}}}
	_, out := f.send(req)
	choices := out["data"].(map[string]any)["choices"].([]any)
	var names []string
	for _, c := range choices {
		names = append(names, c.(map[string]any)["name"].(string))
	}
	// Expense categories containing "o": Food, Transport, Shopping, Other.
	if got := strings.Join(names, ","); got != "Food,Other,Shopping,Transport" {
		t.Fatalf("choices = %s", got)
	}
}

func TestDeleteConfirmUndo(t *testing.T) {
	f := newFixture(t)
	f.linkedMember("u1")
	f.linkedMember("stranger") // admin of a different household
	f.send(command("u1", "add", map[string]string{"amount": "20", "category": "Transport", "note": "Bus"}))

	_, out := f.send(command("u1", "delete", nil))
	data := out["data"].(map[string]any)
	if data["flags"] != float64(flagEphemeral) {
		t.Fatal("delete list should be private")
	}
	btn := data["components"].([]any)[0].(map[string]any)["components"].([]any)[0].(map[string]any)
	id := strings.TrimPrefix(btn["custom_id"].(string), "del:")
	if !strings.HasPrefix(btn["label"].(string), "Bus · −$20.00") {
		t.Errorf("button label %q", btn["label"])
	}

	// Someone from another household cannot use the button.
	_, out = f.send(click("stranger", "delok:"+id))
	if title, _, _ := embedOf(t, out); title != "Not found" {
		t.Fatalf("stranger delete: %q", title)
	}

	_, out = f.send(click("u1", "del:"+id))
	if title, _, _ := embedOf(t, out); out["type"] != float64(respUpdate) || title != "Delete this entry?" {
		t.Fatalf("confirm: %v %q", out["type"], title)
	}
	_, out = f.send(click("u1", "delok:"+id))
	if title, _, _ := embedOf(t, out); title != "Deleted" {
		t.Fatalf("delete: %q", title)
	}
	_, out = f.send(click("u1", "restore:"+id))
	if title, _, _ := embedOf(t, out); title != "Restored" {
		t.Fatalf("restore: %q", title)
	}
}
