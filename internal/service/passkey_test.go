package service

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository/memory"
	"golang.org/x/oauth2"
)

const testPasskeyOrigin = "https://oig.example"

func TestPasskeyRegistrationAndLogin(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	owner := model.User{UserID: "usr_owner", DisplayName: "Owner", Role: model.RoleOwner}
	other := model.User{UserID: "usr_other", DisplayName: "Other", Role: model.RoleAdmin, PoliceID: "0200"}
	store.SeedUsers(owner, other)
	auth := NewAuthService(store, oauth2.Config{}, "", "test-secret-012345678901234567890", time.Hour, UTCNow)
	passkeys, err := NewPasskeyService(store, auth, testPasskeyOrigin)
	if err != nil {
		t.Fatal(err)
	}
	if err := passkeys.SetPoliceID(ctx, other, owner.UserID, "0012"); !errors.Is(err, apperror.ErrForbidden) {
		t.Fatalf("non-owner changed a login link: %v", err)
	}
	if err := passkeys.SetPoliceID(ctx, owner, owner.UserID, other.PoliceID); !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("duplicate Police ID was accepted: %v", err)
	}
	if err := passkeys.SetPoliceID(ctx, owner, owner.UserID, " 0012 "); err != nil {
		t.Fatal(err)
	}
	owner, err = store.FindUserByID(ctx, owner.UserID)
	if err != nil || owner.PoliceID != "0012" || owner.TokenVersion != 0 {
		t.Fatalf("first link must preserve the ID and current session: %+v, %v", owner, err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	device := testPasskeyDevice{key: key, id: []byte("test-credential")}
	options, registration, err := passkeys.BeginRegistration(owner)
	if err != nil {
		t.Fatal(err)
	}
	attestation := device.registration(t, options.Response.Challenge.String())
	if err := passkeys.FinishRegistration(ctx, other, registration, attestation); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("registration was accepted for another user: %v", err)
	}
	if err := passkeys.FinishRegistration(ctx, owner, registration, attestation); err != nil {
		t.Fatal(err)
	}
	if err := passkeys.FinishRegistration(ctx, owner, registration, attestation); !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("registration replay was accepted: %v", err)
	}
	options, registration, err = passkeys.BeginRegistration(other)
	if err != nil {
		t.Fatal(err)
	}
	if err := passkeys.FinishRegistration(ctx, other, registration, device.registration(t, options.Response.Challenge.String())); !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("credential already assigned to another user was accepted: %v", err)
	}
	newAssertion := func(policeID string, flags byte, origin string) (string, []byte) {
		t.Helper()
		options, state, err := passkeys.BeginLogin(policeID)
		if err != nil {
			t.Fatal(err)
		}
		if len(options.Response.AllowedCredentials) != 0 {
			t.Fatal("login options disclose enrolled credentials")
		}
		return state, device.assertion(t, options.Response.Challenge.String(), owner.UserID, flags, origin)
	}
	for _, test := range []struct {
		name, id, origin string
		flags            byte
	}{
		{"unknown id", "9999", testPasskeyOrigin, 0x05},
		{"different user", other.PoliceID, testPasskeyOrigin, 0x05},
		{"different origin", owner.PoliceID, "https://different.example", 0x05},
		{"no user verification", owner.PoliceID, testPasskeyOrigin, 0x01},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, assertion := newAssertion(test.id, test.flags, test.origin)
			if _, err := passkeys.FinishLogin(ctx, state, assertion); !errors.Is(err, apperror.ErrUnauthorized) {
				t.Fatalf("expected unauthenticated, got %v", err)
			}
		})
	}
	state, assertion := newAssertion(owner.PoliceID, 0x05, testPasskeyOrigin)
	if _, err := passkeys.FinishLogin(ctx, "", assertion); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("missing state was accepted: %v", err)
	}
	login, err := passkeys.FinishLogin(ctx, state, assertion)
	if err != nil {
		t.Fatal(err)
	}
	actor, err := auth.Authenticate(ctx, login.AccessToken)
	if err != nil || actor.UserID != owner.UserID {
		t.Fatalf("login did not issue an OIG session for the linked user: %+v, %v", actor, err)
	}
	if _, err := passkeys.FinishLogin(ctx, state, assertion); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("login replay was accepted: %v", err)
	}
	if err := passkeys.SetPoliceID(ctx, actor, owner.UserID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Authenticate(ctx, login.AccessToken); !errors.Is(err, apperror.ErrUnauthorized) {
		t.Fatalf("existing session survived unlinking: %v", err)
	}
	if len(store.Audits) != 4 || store.Audits[1].Action != "auth.passkey_registered" || store.Audits[2].Action != "auth.passkey_login" {
		t.Fatalf("expected link, enrollment, login and unlink audits, got %+v", store.Audits)
	}
}

type testPasskeyDevice struct {
	key *ecdsa.PrivateKey
	id  []byte
}

func (d testPasskeyDevice) registration(t *testing.T, challenge string) []byte {
	t.Helper()
	data := testAuthenticatorData(0x45)
	data = append(data, make([]byte, 16)...)
	data = binary.BigEndian.AppendUint16(data, uint16(len(d.id)))
	data = append(data, d.id...)
	cose, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1,
		-2: d.key.X.FillBytes(make([]byte, 32)), -3: d.key.Y.FillBytes(make([]byte, 32))})
	if err != nil {
		t.Fatal(err)
	}
	attestation, err := webauthncbor.Marshal(map[string]any{
		"fmt": "none", "authData": append(data, cose...), "attStmt": map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return d.credential(t, map[string][]byte{
		"clientDataJSON":    testClientData(t, "webauthn.create", challenge, testPasskeyOrigin),
		"attestationObject": attestation,
	})
}

func (d testPasskeyDevice) assertion(t *testing.T, challenge, userID string, flags byte, origin string) []byte {
	t.Helper()
	data := testAuthenticatorData(flags)
	client := testClientData(t, "webauthn.get", challenge, origin)
	clientHash := sha256.Sum256(client)
	message := sha256.Sum256(append(append([]byte(nil), data...), clientHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, d.key, message[:])
	if err != nil {
		t.Fatal(err)
	}
	return d.credential(t, map[string][]byte{
		"clientDataJSON": client, "authenticatorData": data, "signature": signature, "userHandle": []byte(userID),
	})
}

func (d testPasskeyDevice) credential(t *testing.T, data map[string][]byte) []byte {
	t.Helper()
	encoded := make(map[string]string, len(data))
	for key, value := range data {
		encoded[key] = base64.RawURLEncoding.EncodeToString(value)
	}
	id := base64.RawURLEncoding.EncodeToString(d.id)
	return testPasskeyJSON(t, map[string]any{"id": id, "rawId": id, "type": "public-key", "response": encoded})
}

func testAuthenticatorData(flags byte) []byte {
	rpHash := sha256.Sum256([]byte("oig.example"))
	return binary.BigEndian.AppendUint32(append(rpHash[:], flags), 0)
}

func testClientData(t *testing.T, kind, challenge, origin string) []byte {
	t.Helper()
	return testPasskeyJSON(t, map[string]string{"type": kind, "challenge": challenge, "origin": origin})
}

func testPasskeyJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
