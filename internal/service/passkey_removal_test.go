package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository/memory"
	"golang.org/x/oauth2"
)

func newPasskeyRemovalFixture(t *testing.T) (*memory.Store, *AuthService, *PasswordService, *PasskeyService) {
	t.Helper()
	store := memory.New()
	auth := NewAuthService(store, oauth2.Config{}, "", "test-secret-012345678901234567890", time.Hour, fixedTime)
	passkeys, err := NewPasskeyService(store, auth, "https://oig.example")
	if err != nil {
		t.Fatal(err)
	}
	return store, auth, NewPasswordService(store, auth, false), passkeys
}

func TestUserRemovesOwnPasskey(t *testing.T) {
	ctx := context.Background()
	store, auth, passwords, _ := newPasskeyRemovalFixture(t)
	const client = "192.0.2.1"
	const password = "a synthetic password"
	withPassword := model.User{UserID: "usr_a", PoliceID: "0012", Role: model.RoleAdmin, Passkey: []byte("credential-a"), PasskeyIDHash: "hash-a"}
	store.SeedUsers(withPassword)
	setup, err := passwords.Set(ctx, store.Users["usr_a"], "", password, client)
	if err != nil {
		t.Fatal(err)
	}
	actor, err := auth.Authenticate(ctx, setup.AccessToken)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := passwords.RemovePasskey(ctx, actor, "", client); !isCurrentPasswordError(err) {
		t.Fatalf("removal without the password = %v", err)
	}
	if _, err := passwords.RemovePasskey(ctx, actor, "wrong synthetic password", client); !isCurrentPasswordError(err) {
		t.Fatalf("removal with a wrong password = %v", err)
	}
	if len(store.Users["usr_a"].Passkey) == 0 {
		t.Fatal("the Passkey was removed without a valid password")
	}

	result, err := passwords.RemovePasskey(ctx, actor, password, client)
	if err != nil {
		t.Fatal(err)
	}
	stored := store.Users["usr_a"]
	if len(stored.Passkey) != 0 || stored.PasskeyIDHash != "" || len(stored.PasswordHash) == 0 || stored.PoliceID != "0012" {
		t.Fatalf("stored account after removal = %+v", stored)
	}
	if result.User.Passkey != nil {
		t.Fatal("the refreshed session still reports a Passkey")
	}
	if _, err := auth.Authenticate(ctx, setup.AccessToken); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("an earlier session survived: %v", err)
	}
	if _, err := auth.Authenticate(ctx, result.AccessToken); err != nil {
		t.Fatalf("the refreshed session is invalid: %v", err)
	}
	if last := store.Audits[len(store.Audits)-1]; last.Action != "auth.passkey_removed" || last.ResourceID != "usr_a" {
		t.Fatalf("audit = %+v", last)
	}
	if _, err := passwords.RemovePasskey(ctx, stored, password, client); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("removing a Passkey that is not there = %v", err)
	}
}

func TestUserWithoutPasswordRemovesPasskeyDirectly(t *testing.T) {
	ctx := context.Background()
	store, _, passwords, _ := newPasskeyRemovalFixture(t)
	store.SeedUsers(model.User{UserID: "usr_b", PoliceID: "0013", Role: model.RoleScreener, Passkey: []byte("credential-b")})
	if _, err := passwords.RemovePasskey(ctx, store.Users["usr_b"], "", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if len(store.Users["usr_b"].Passkey) != 0 {
		t.Fatal("the Passkey is still stored")
	}
}

func TestOwnPasskeyRemovalRules(t *testing.T) {
	ctx := context.Background()
	_, _, passwords, _ := newPasskeyRemovalFixture(t)
	for name, actor := range map[string]model.User{
		"guest":        {UserID: "usr_g", PoliceID: "0001", Role: model.RoleGuest, Passkey: []byte("x")},
		"no Police ID": {UserID: "usr_n", Role: model.RoleAdmin, Passkey: []byte("x")},
	} {
		if _, err := passwords.RemovePasskey(ctx, actor, "", "192.0.2.1"); !errors.Is(err, apperror.ErrForbidden) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestOwnerResetsAnotherUsersPasskey(t *testing.T) {
	ctx := context.Background()
	store, auth, passwords, passkeys := newPasskeyRemovalFixture(t)
	owner := model.User{UserID: "usr_owner", PoliceID: "0001", Role: model.RoleOwner, Passkey: []byte("owner-credential")}
	target := model.User{UserID: "usr_target", DiscordID: "7", DisplayName: "New Admin", PoliceID: "0042", Role: model.RoleAdmin, Passkey: []byte("credential-t")}
	otherOwner := model.User{UserID: "usr_owner2", PoliceID: "0002", Role: model.RoleOwner, Passkey: []byte("x")}
	noPasskey := model.User{UserID: "usr_none", PoliceID: "0043", Role: model.RoleAdmin}
	closedAt := fixedTime()
	closed := model.User{UserID: "usr_closed", Role: model.RoleAdmin, Passkey: []byte("x"), DeactivatedAt: &closedAt}
	store.SeedUsers(owner, target, otherOwner, noPasskey, closed)
	session, err := passwords.Set(ctx, store.Users["usr_target"], "", "a synthetic password", "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	before := len(store.Audits)

	for name, tc := range map[string]struct {
		actor  model.User
		target string
		want   error
	}{
		"only an Owner":  {model.User{UserID: "usr_admin", Role: model.RoleAdmin}, "usr_target", apperror.ErrForbidden},
		"not an Owner":   {owner, "usr_owner2", apperror.ErrForbidden},
		"not oneself":    {owner, "usr_owner", apperror.ErrForbidden},
		"no Passkey":     {owner, "usr_none", apperror.ErrNotFound},
		"closed account": {owner, "usr_closed", apperror.ErrNotFound},
		"unknown user":   {owner, "usr_missing", apperror.ErrNotFound},
	} {
		if err := passkeys.ResetPasskey(ctx, tc.actor, tc.target); !errors.Is(err, tc.want) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if len(store.Audits) != before {
		t.Fatal("rejected resets wrote audits")
	}

	if err := passkeys.ResetPasskey(ctx, owner, "usr_target"); err != nil {
		t.Fatal(err)
	}
	stored := store.Users["usr_target"]
	if len(stored.Passkey) != 0 || len(stored.PasswordHash) == 0 || stored.PoliceID != "0042" {
		t.Fatalf("account after reset = %+v", stored)
	}
	if _, err := auth.Authenticate(ctx, session.AccessToken); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("an open session survived the reset: %v", err)
	}
	if last := store.Audits[len(store.Audits)-1]; last.Action != "user.passkey_reset" || last.ActorID != "usr_owner" || last.ResourceID != "usr_target" {
		t.Fatalf("audit = %+v", last)
	}
}

func isCurrentPasswordError(err error) bool {
	var validation *apperror.ValidationError
	return errors.As(err, &validation) && validation.Details[0].Field == "currentPassword"
}
