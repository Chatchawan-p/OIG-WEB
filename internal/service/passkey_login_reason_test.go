package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
)

// The client only ever gets a generic 401, so each rejected passkey login must carry a distinct reason for the log.
func TestPasskeyLoginFailuresCarryALoggableReason(t *testing.T) {
	ctx := context.Background()
	store, _, _, passkeys := newPasskeyRemovalFixture(t)
	store.SeedUsers(model.User{UserID: "usr_p", PoliceID: "6701", Role: model.RoleAdmin})

	if _, err := passkeys.FinishLogin(ctx, "", []byte(`{}`)); !errors.Is(err, apperror.ErrUnauthorized) || !strings.Contains(err.Error(), "state cookie") {
		t.Fatalf("missing state = %v", err)
	}

	_, state, err := passkeys.BeginLogin("6701")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := passkeys.FinishLogin(ctx, state, []byte(`not json`)); !errors.Is(err, apperror.ErrUnauthorized) || !strings.Contains(err.Error(), "unreadable assertion") {
		t.Fatalf("bad body = %v", err)
	}
}
