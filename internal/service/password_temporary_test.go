package service

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository/memory"
	"golang.org/x/oauth2"
)

type temporaryPasswordFixture struct {
	store     *memory.Store
	auth      *AuthService
	passwords *PasswordService
	owner     model.User
	target    model.User
	now       *time.Time
}

func newTemporaryPasswordFixture(t *testing.T) *temporaryPasswordFixture {
	t.Helper()
	now := fixedTime()
	store := memory.New()
	owner := model.User{UserID: "usr_owner", DiscordID: "1", DisplayName: "Owner", PoliceID: "0001", Role: model.RoleOwner}
	target := model.User{UserID: "usr_target", DiscordID: "2", DisplayName: "New Admin", PoliceID: "0012", Role: model.RoleAdmin}
	store.SeedUsers(owner, target)
	auth := NewAuthService(store, oauth2.Config{}, "", "test-secret-012345678901234567890", time.Hour, func() time.Time { return now })
	return &temporaryPasswordFixture{store: store, auth: auth, passwords: NewPasswordService(store, auth, false), owner: owner, target: target, now: &now}
}

func TestTemporaryPasswordWorksForSevenDaysAndIsReplacedByTheUsersOwn(t *testing.T) {
	ctx := context.Background()
	f := newTemporaryPasswordFixture(t)
	const client = "192.0.2.1"

	issued, err := f.passwords.IssueTemporary(ctx, f.owner, f.target.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if len(issued.Password) != temporaryPasswordLength || strings.Trim(issued.Password, temporaryPasswordAlphabet) != "" {
		t.Fatalf("unexpected temporary password shape %q", issued.Password)
	}
	if want := f.now.Add(7 * 24 * time.Hour); !issued.ExpiresAt.Equal(want) {
		t.Fatalf("expires at %v, want %v", issued.ExpiresAt, want)
	}
	stored := f.store.Users[f.target.UserID]
	if bytes.Contains(stored.PasswordHash, []byte(issued.Password)) || stored.PasswordExpiresAt == nil || !stored.PasswordExpiresAt.Equal(issued.ExpiresAt) {
		t.Fatalf("stored password state was wrong: %+v", stored)
	}
	last := f.store.Audits[len(f.store.Audits)-1]
	if last.Action != "user.temporary_password_issued" || last.ResourceID != f.target.UserID || last.ActorID != f.owner.UserID || strings.Contains(last.Description, issued.Password) {
		t.Fatalf("audit = %+v", last)
	}

	login, err := f.passwords.Login(ctx, f.target.PoliceID, issued.Password, client)
	if err != nil {
		t.Fatalf("login with the temporary password failed: %v", err)
	}
	actor, err := f.auth.Authenticate(ctx, login.AccessToken)
	if err != nil {
		t.Fatal(err)
	}

	// The last moment before it expires the password still works; at the expiry it does not.
	*f.now = issued.ExpiresAt.Add(-time.Second)
	if _, err := f.passwords.Login(ctx, f.target.PoliceID, issued.Password, client); err != nil {
		t.Fatalf("login just before expiry failed: %v", err)
	}
	*f.now = issued.ExpiresAt
	if _, err := f.passwords.Login(ctx, f.target.PoliceID, issued.Password, client); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("login at expiry = %v", err)
	}

	// Choosing their own password (signed in before it expired) makes the account permanent.
	*f.now = issued.ExpiresAt.Add(-time.Hour)
	const own = "my own synthetic password"
	if _, err := f.passwords.Set(ctx, actor, issued.Password, own, client); err != nil {
		t.Fatal(err)
	}
	if f.store.Users[f.target.UserID].PasswordExpiresAt != nil {
		t.Fatal("the user's own password still carries an expiry")
	}
	*f.now = issued.ExpiresAt.Add(30 * 24 * time.Hour)
	if _, err := f.passwords.Login(ctx, f.target.PoliceID, own, client); err != nil {
		t.Fatalf("login with the user's own password after the old expiry failed: %v", err)
	}
	if _, err := f.passwords.Login(ctx, f.target.PoliceID, issued.Password, client); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("the temporary password still works after being replaced: %v", err)
	}
}

func TestExpiredTemporaryPasswordCannotBeUsedAsCurrentPassword(t *testing.T) {
	ctx := context.Background()
	f := newTemporaryPasswordFixture(t)
	issued, err := f.passwords.IssueTemporary(ctx, f.owner, f.target.UserID)
	if err != nil {
		t.Fatal(err)
	}
	actor := f.store.Users[f.target.UserID]
	*f.now = issued.ExpiresAt.Add(time.Minute)
	_, err = f.passwords.Set(ctx, actor, issued.Password, "another synthetic password", "192.0.2.1")
	var validation *apperror.ValidationError
	if !errors.As(err, &validation) || validation.Details[0].Field != "currentPassword" {
		t.Fatalf("expired temporary password accepted as the current password: %v", err)
	}
}

func TestIssuingTemporaryPasswordEndsOpenSessions(t *testing.T) {
	ctx := context.Background()
	f := newTemporaryPasswordFixture(t)
	const client = "192.0.2.1"
	setup, err := f.passwords.Set(ctx, f.target, "", "an earlier synthetic password", client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.passwords.IssueTemporary(ctx, f.owner, f.target.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.auth.Authenticate(ctx, setup.AccessToken); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("an open session survived the reset: %v", err)
	}
	if _, err := f.passwords.Login(ctx, f.target.PoliceID, "an earlier synthetic password", client); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("the replaced password still works: %v", err)
	}
}

func TestIssueTemporaryPasswordRules(t *testing.T) {
	ctx := context.Background()
	f := newTemporaryPasswordFixture(t)
	otherOwner := model.User{UserID: "usr_owner2", DiscordID: "3", PoliceID: "0002", Role: model.RoleOwner}
	guest := model.User{UserID: "usr_guest", DiscordID: "4", PoliceID: "0003", Role: model.RoleGuest}
	unlinked := model.User{UserID: "usr_unlinked", DiscordID: "5", Role: model.RoleAdmin}
	closedAt := fixedTime()
	closed := model.User{UserID: "usr_closed", DiscordID: "6", Role: model.RoleAdmin, DeactivatedAt: &closedAt}
	f.store.SeedUsers(otherOwner, guest, unlinked, closed)

	var validation *apperror.ValidationError
	for _, tc := range []struct {
		name   string
		actor  model.User
		target string
		check  func(error) bool
	}{
		{"only an Owner may issue one", model.User{UserID: "usr_admin", Role: model.RoleAdmin}, f.target.UserID, func(err error) bool { return errors.Is(err, apperror.ErrForbidden) }},
		{"not for the caller's own account", f.owner, f.owner.UserID, func(err error) bool { return errors.Is(err, apperror.ErrForbidden) }},
		{"not for another Owner", f.owner, otherOwner.UserID, func(err error) bool { return errors.Is(err, apperror.ErrForbidden) }},
		{"not for a Guest", f.owner, guest.UserID, func(err error) bool { return errors.As(err, &validation) }},
		{"needs a linked Police ID", f.owner, unlinked.UserID, func(err error) bool { return errors.As(err, &validation) }},
		{"not for a closed account", f.owner, closed.UserID, func(err error) bool { return errors.Is(err, apperror.ErrNotFound) }},
		{"unknown user", f.owner, "usr_missing", func(err error) bool { return errors.Is(err, apperror.ErrNotFound) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := f.passwords.IssueTemporary(ctx, tc.actor, tc.target); !tc.check(err) {
				t.Fatalf("error = %v", err)
			}
		})
	}
	if len(f.store.Audits) != 0 {
		t.Fatalf("rejected requests wrote audits: %+v", f.store.Audits)
	}
}
