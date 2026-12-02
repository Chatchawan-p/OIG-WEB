package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository/memory"
	"golang.org/x/oauth2"
)

func TestPasswordSetupLoginAndChange(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	user := model.User{UserID: "usr_test", PoliceID: "0012", Role: model.RoleAdmin}
	store.SeedUsers(user)
	auth := NewAuthService(store, oauth2.Config{}, "", "test-secret-012345678901234567890", time.Hour, fixedTime)
	passwords := NewPasswordService(store, auth, false)
	const initial = " a synthetic password "
	const replacement = "another synthetic password"
	const client = "192.0.2.1"

	if _, err := passwords.Set(ctx, model.User{Role: model.RoleAdmin}, "", initial, client); !errors.Is(err, apperror.ErrForbidden) {
		t.Fatalf("setup without a linked Police ID = %v", err)
	}
	if _, err := passwords.Set(ctx, user, "", "too short", client); err == nil {
		t.Fatal("short password was accepted")
	}
	setup, err := passwords.Set(ctx, user, "", initial, client)
	if err != nil {
		t.Fatal(err)
	}
	actor, err := auth.Authenticate(ctx, setup.AccessToken)
	if err != nil || len(actor.PasswordHash) != passwordHashSize || bytes.Contains(actor.PasswordHash, []byte(initial)) {
		t.Fatalf("stored password or setup session was invalid: %v", err)
	}
	for _, attempt := range []struct{ policeID, password string }{
		{user.PoliceID, "wrong synthetic password"},
		{"9999", initial},
		{"12", initial},
		{user.PoliceID, "a synthetic password"},
	} {
		if _, err := passwords.Login(ctx, attempt.policeID, attempt.password, client); !errors.Is(err, apperror.ErrUnauthorized) {
			t.Fatalf("invalid login did not return unauthorized: %v", err)
		}
	}
	firstLogin, err := passwords.Login(ctx, user.PoliceID, initial, client)
	if err != nil || firstLogin.User.UserID != user.UserID {
		t.Fatalf("password login failed: %v", err)
	}
	var validation *apperror.ValidationError
	if _, err := passwords.Set(ctx, actor, "wrong synthetic password", replacement, client); !errors.As(err, &validation) || validation.Details[0].Field != "currentPassword" {
		t.Fatalf("incorrect current password was accepted: %v", err)
	}
	changed, err := passwords.Set(ctx, actor, initial, replacement, client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Authenticate(ctx, firstLogin.AccessToken); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("prior token remained valid after password change: %v", err)
	}
	if _, err := auth.Authenticate(ctx, changed.AccessToken); err != nil {
		t.Fatalf("refreshed session was invalid: %v", err)
	}
	if _, err := passwords.Login(ctx, user.PoliceID, initial, client); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("old password accepted after change: %v", err)
	}
	if _, err := passwords.Login(ctx, user.PoliceID, replacement, client); err != nil {
		t.Fatalf("new password login failed: %v", err)
	}
	if len(store.Audits) != 2 || store.Audits[0].Action != "auth.password_set" || store.Audits[1].Action != "auth.password_changed" {
		t.Fatalf("password audits = %+v", store.Audits)
	}
}

func TestPasswordAttemptsAcrossIPAddresses(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	now := fixedTime()
	auth := NewAuthService(store, oauth2.Config{}, "", "test-secret-012345678901234567890", time.Hour, func() time.Time { return now })
	passwords := NewPasswordService(store, auth, false)
	for i := range passwordAccountLimit {
		if err := passwords.allowAttempts(ctx, "0024", fmt.Sprintf("192.0.2.%d", i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if err := passwords.allowAttempts(ctx, "0024", "192.0.2.200"); !errors.Is(err, apperror.ErrRateLimited) {
		t.Fatalf("account attempt limit bypassed using another IP: %v", err)
	}
	now = now.Add(passwordWindow)
	if err := passwords.allowAttempts(ctx, "0024", "192.0.2.200"); err != nil {
		t.Fatalf("attempts did not reset in the next window: %v", err)
	}
}

func TestShortPasswordInTestEnvironment(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	user := model.User{UserID: "usr_test", PoliceID: "0012", Role: model.RoleAdmin}
	store.SeedUsers(user)
	auth := NewAuthService(store, oauth2.Config{}, "", "test-secret-012345678901234567890", time.Hour, fixedTime)
	passwords := NewPasswordService(store, auth, true)
	if passwords.MinLength() != 1 {
		t.Fatalf("test password minimum = %d", passwords.MinLength())
	}
	for _, blank := range []string{"", " "} {
		var validation *apperror.ValidationError
		if _, err := passwords.Set(ctx, user, "", blank, "192.0.2.1"); !errors.As(err, &validation) {
			t.Fatalf("blank test password was accepted: %v", err)
		}
	}
	if _, err := passwords.Set(ctx, user, "", "ก", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if _, err := passwords.Login(ctx, user.PoliceID, "ก", "192.0.2.1"); err != nil {
		t.Fatalf("short password login failed in the test environment: %v", err)
	}
	standard := NewPasswordService(store, auth, false)
	if _, err := standard.Login(ctx, user.PoliceID, "ก", "192.0.2.1"); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("short password login was accepted with the standard policy: %v", err)
	}
}
