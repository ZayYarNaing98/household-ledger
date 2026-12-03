package ledger_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
)

func TestHashAndCheckPassword(t *testing.T) {
	hash := ledger.HashPassword("correct horse battery")
	if ok, err := ledger.CheckPassword("correct horse battery", hash); err != nil || !ok {
		t.Fatalf("right password: ok=%v err=%v", ok, err)
	}
	if ok, _ := ledger.CheckPassword("wrong password!", hash); ok {
		t.Fatal("wrong password accepted")
	}
	if a, b := ledger.HashPassword("same"), ledger.HashPassword("same"); a == b {
		t.Fatal("hashes must be salted")
	}
	if _, err := ledger.CheckPassword("x", "$2a$10$notargon"); err == nil {
		t.Fatal("unknown hash format should error")
	}
}

func TestCredentialRules(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	admin := household(t, svc, "UTC")
	other := household(t, svc, "UTC")

	tests := []struct {
		name, member, username, password, wantField string
	}{
		{"ok", admin.ID, "Alex", "long enough pw", ""},
		{"short password", admin.ID, "alex", "short", "password"},
		{"short username", admin.ID, "al", "long enough pw", "username"},
		{"bad characters", admin.ID, "alex tan", "long enough pw", "username"},
		{"taken by another member", other.ID, "ALEX", "long enough pw", "username"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := svc.SetCredentials(ctx, tt.member, tt.username, tt.password)
			if tt.wantField == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var ve *ledger.ValidationError
			if !errors.As(err, &ve) || ve.Field != tt.wantField {
				t.Fatalf("want validation error on %q, got %v", tt.wantField, err)
			}
		})
	}
}

func TestLoginSessionLifecycle(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	admin := household(t, svc, "UTC")
	if _, err := svc.SetCredentials(ctx, admin.ID, "alex", "long enough pw"); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ user, pass string }{
		{"alex", "wrong password"},
		{"nobody", "long enough pw"},
		{"alex", ""},
	} {
		if _, err := svc.Login(ctx, tc.user, tc.pass); !errors.Is(err, ledger.ErrUnauthorized) {
			t.Errorf("login %q/%q: got %v, want ErrUnauthorized", tc.user, tc.pass, err)
		}
	}

	sess, err := svc.Login(ctx, " ALEX ", "long enough pw") // username is case-insensitive
	if err != nil {
		t.Fatal(err)
	}
	m, err := svc.AuthenticateSession(ctx, sess.Token)
	if err != nil || m.ID != admin.ID || m.Username != "alex" {
		t.Fatalf("session auth: %+v, %v", m, err)
	}

	// Sessions expire.
	svc.SetClock(func() time.Time { return time.Now().Add(ledger.SessionTTL + time.Hour) })
	if _, err := svc.AuthenticateSession(ctx, sess.Token); !errors.Is(err, ledger.ErrUnauthorized) {
		t.Fatalf("expired session: got %v", err)
	}
	svc.SetClock(time.Now)

	// Logout ends the session.
	sess, _ = svc.Login(ctx, "alex", "long enough pw")
	if err := svc.Logout(ctx, sess.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AuthenticateSession(ctx, sess.Token); !errors.Is(err, ledger.ErrUnauthorized) {
		t.Fatalf("after logout: got %v", err)
	}
}

func TestChangePasswordSignsOutOtherSessions(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	admin := household(t, svc, "UTC")
	admin, _ = svc.SetCredentials(ctx, admin.ID, "alex", "old password 1")

	phone, _ := svc.Login(ctx, "alex", "old password 1")
	laptop, _ := svc.Login(ctx, "alex", "old password 1")

	var ve *ledger.ValidationError
	if _, err := svc.ChangePassword(ctx, admin, "not the password", "new password 22"); !errors.As(err, &ve) || ve.Field != "current_password" {
		t.Fatalf("wrong current password: %v", err)
	}
	if _, err := svc.ChangePassword(ctx, admin, "old password 1", "short"); !errors.As(err, &ve) || ve.Field != "new_password" {
		t.Fatalf("short new password: %v", err)
	}

	fresh, err := svc.ChangePassword(ctx, admin, "old password 1", "new password 22")
	if err != nil {
		t.Fatal(err)
	}
	for name, tok := range map[string]string{"phone": phone.Token, "laptop": laptop.Token} {
		if _, err := svc.AuthenticateSession(ctx, tok); !errors.Is(err, ledger.ErrUnauthorized) {
			t.Errorf("%s session still valid after password change", name)
		}
	}
	if _, err := svc.AuthenticateSession(ctx, fresh.Token); err != nil {
		t.Errorf("fresh session: %v", err)
	}
	if _, err := svc.Login(ctx, "alex", "old password 1"); !errors.Is(err, ledger.ErrUnauthorized) {
		t.Error("old password still works")
	}
	if _, err := svc.Login(ctx, "alex", "new password 22"); err != nil {
		t.Errorf("new password: %v", err)
	}
}

func TestRegisterValidation(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	ok := ledger.NewHousehold{HouseholdName: "Home", Name: "Alex", Username: "alex", Password: "long enough pw"}
	first, err := svc.Register(ctx, ok)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		field  string
		change func(*ledger.NewHousehold)
	}{
		{"username", func(*ledger.NewHousehold) {}}, // taken
		{"username", func(in *ledger.NewHousehold) { in.Username = "" }},
		{"password", func(in *ledger.NewHousehold) { in.Password = "short" }},
		{"name", func(in *ledger.NewHousehold) { in.Name = " " }},
		{"household_name", func(in *ledger.NewHousehold) { in.HouseholdName = "" }},
		{"currency", func(in *ledger.NewHousehold) { in.Currency = "dollars" }},
		{"timezone", func(in *ledger.NewHousehold) { in.Timezone = "Local" }},
	}
	for _, tt := range tests {
		in := ok
		tt.change(&in)
		var ve *ledger.ValidationError
		if _, err := svc.Register(ctx, in); !errors.As(err, &ve) || ve.Field != tt.field {
			t.Errorf("%+v: got %v, want a validation error on %q", in, err, tt.field)
		}
	}

	// A second account gets its own household, even with the same name.
	other := ok
	other.Username = "robin"
	second, err := svc.Register(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	if second.Member.HouseholdID == first.Member.HouseholdID {
		t.Fatal("registering joined an existing household")
	}
}

func TestInvite(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	admin := household(t, svc, "UTC")
	join := func(code, username string) (ledger.Session, error) {
		return svc.Join(ctx, ledger.JoinRequest{InviteCode: code, Name: "Sam", Username: username, Password: "long enough pw"})
	}
	wantInvalid := func(name, field string, err error) {
		t.Helper()
		var ve *ledger.ValidationError
		if !errors.As(err, &ve) || ve.Field != field {
			t.Errorf("%s: got %v, want a validation error on %q", name, err, field)
		}
	}

	_, err := join("", "sam")
	wantInvalid("empty code", "invite_code", err)

	replaced, _, _ := svc.NewInvite(ctx, admin)
	code, _, err := svc.NewInvite(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	_, err = join(replaced, "sam")
	wantInvalid("replaced code", "invite_code", err)

	// A taken username does not use up the code.
	_, err = join(code, admin.Username)
	wantInvalid("taken username", "username", err)

	sess, err := join(" "+strings.ToLower(strings.ReplaceAll(code, "-", " ")), "sam")
	if err != nil {
		t.Fatal(err)
	}
	if sess.Member.HouseholdID != admin.HouseholdID || sess.Member.IsAdmin() {
		t.Fatalf("joined as %+v", sess.Member)
	}
	_, err = join(code, "jo.")
	wantInvalid("used code", "invite_code", err)

	if _, _, err := svc.NewInvite(ctx, sess.Member); !errors.Is(err, ledger.ErrForbidden) {
		t.Errorf("member inviting: got %v, want ErrForbidden", err)
	}

	code, expires, _ := svc.NewInvite(ctx, admin)
	svc.SetClock(func() time.Time { return expires })
	_, err = join(code, "jo.")
	wantInvalid("expired code", "invite_code", err)
}
