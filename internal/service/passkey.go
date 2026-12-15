package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/golang-jwt/jwt/v5"
	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository"
)

const (
	PasskeyTimeout  = 3 * time.Minute
	passkeyAudience = "oig-passkey"
)

var policeIDPattern = regexp.MustCompile("^[0-9]{1,64}$")

type PasskeyService struct {
	users  repository.PasskeyRepository
	auth   *AuthService
	web    *webauthn.WebAuthn
	origin string
}

type passkeySession struct {
	Kind         string               `json:"kind"`
	PoliceID     string               `json:"policeId"`
	TokenVersion int64                `json:"tokenVersion,omitempty"`
	Ceremony     webauthn.SessionData `json:"ceremony"`
	jwt.RegisteredClaims
}

type passkeyUser struct {
	model.User
	credentials []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte                         { return []byte(u.UserID) }
func (u passkeyUser) WebAuthnName() string                       { return u.PoliceID }
func (u passkeyUser) WebAuthnDisplayName() string                { return u.DisplayName }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

func NewPasskeyService(users repository.PasskeyRepository, auth *AuthService, origin string) (*PasskeyService, error) {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		(parsed.Scheme != "https" && !(parsed.Scheme == "http" && parsed.Hostname() == "localhost")) {
		return nil, errors.New("passkey origin must be an HTTPS origin or HTTP localhost")
	}

	web, err := webauthn.New(&webauthn.Config{
		RPID:                   parsed.Hostname(),
		RPDisplayName:          "OIG",
		RPOrigins:              []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired},
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Enforce: true, Timeout: PasskeyTimeout},
			Registration: webauthn.TimeoutConfig{Enforce: true, Timeout: PasskeyTimeout},
		},
	})
	if err != nil {
		return nil, err
	}
	return &PasskeyService{users: users, auth: auth, web: web, origin: origin}, nil
}

func (s *PasskeyService) Origin() string { return s.origin }

func (s *PasskeyService) SetPoliceID(ctx context.Context, actor model.User, targetID, policeID string) error {
	if actor.Role != model.RoleOwner {
		return apperror.ErrForbidden
	}
	policeID = strings.TrimSpace(policeID)
	if policeID != "" && !policeIDPattern.MatchString(policeID) {
		return invalidPoliceID()
	}
	target, err := s.users.FindUserByID(ctx, targetID)
	if err != nil {
		return err
	}
	if !target.Active() {
		return apperror.ErrNotFound
	}
	if policeID == target.PoliceID {
		return nil
	}
	audit, err := newAudit(actor, "user.police_id_changed", "user", target.UserID, "เปลี่ยน Police ID สำหรับเข้าสู่ระบบ", s.auth.now())
	if err != nil {
		return err
	}
	return s.users.SetUserPoliceID(ctx, target, policeID, audit)
}

// ResetPasskey deletes another user's Passkey (Owner only), for example when their device was lost or the Passkey
// stopped working. Their Police ID and password stay, other sessions of the account end, and they can register a
// new Passkey after signing in. Owners and the caller's own account are left to the self-service removal.
func (s *PasskeyService) ResetPasskey(ctx context.Context, actor model.User, targetID string) error {
	if actor.Role != model.RoleOwner {
		return apperror.ErrForbidden
	}
	target, err := s.users.FindUserByID(ctx, targetID)
	if err != nil {
		return err
	}
	if !target.Active() || len(target.Passkey) == 0 {
		return apperror.ErrNotFound
	}
	if target.UserID == actor.UserID || target.Role == model.RoleOwner {
		return apperror.ErrForbidden
	}
	description := fmt.Sprintf("ล้าง Passkey ของ %s (%s) และยกเลิกเซสชันเดิม", target.DisplayName, target.DiscordID)
	audit, err := newAudit(actor, "user.passkey_reset", "user", target.UserID, description, s.auth.now())
	if err != nil {
		return err
	}
	return s.users.RemovePasskey(ctx, target, audit)
}

func (s *PasskeyService) BeginRegistration(actor model.User) (*protocol.CredentialCreation, string, error) {
	if actor.Role == model.RoleGuest || actor.PoliceID == "" {
		return nil, "", apperror.ErrForbidden
	}
	if len(actor.Passkey) != 0 {
		return nil, "", apperror.ErrConflict
	}
	options, ceremony, err := s.web.BeginRegistration(passkeyUser{User: actor}, webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired))
	if err != nil {
		return nil, "", err
	}
	state, err := s.signSession(passkeySession{
		Kind: "register", PoliceID: actor.PoliceID, TokenVersion: actor.TokenVersion, Ceremony: *ceremony,
		RegisteredClaims: jwt.RegisteredClaims{Subject: actor.UserID},
	})
	return options, state, err
}

func (s *PasskeyService) FinishRegistration(ctx context.Context, actor model.User, state string, raw []byte) error {
	session, err := s.readSession(state, "register")
	if err != nil {
		return fmt.Errorf("passkey registration: state cookie missing, expired or invalid: %w", apperror.ErrUnauthorized)
	}
	if actor.Role == model.RoleGuest || actor.PoliceID == "" || session.PoliceID != actor.PoliceID ||
		session.Subject != actor.UserID || session.TokenVersion != actor.TokenVersion {
		return fmt.Errorf("passkey registration: account changed since registration started (Police ID or sessions): %w", apperror.ErrUnauthorized)
	}
	if len(actor.Passkey) != 0 {
		return apperror.ErrConflict
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(raw)
	if err != nil {
		return apperror.ErrInvalid
	}
	credential, err := s.web.CreateCredential(passkeyUser{User: actor}, session.Ceremony, parsed)
	if err != nil || len(credential.ID) == 0 || len(credential.ID) > 1023 {
		return fmt.Errorf("passkey registration: credential rejected (origin/RP ID mismatch or bad response): %v: %w", err, apperror.ErrInvalid)
	}
	data, err := json.Marshal(credential)
	if err != nil {
		return err
	}
	audit, err := newAudit(actor, "auth.passkey_registered", "user", actor.UserID, "ลงทะเบียน Passkey", s.auth.now())
	if err != nil {
		return err
	}
	credentialIDHash := sha256.Sum256(credential.ID)
	return s.users.SavePasskey(ctx, actor, hex.EncodeToString(credentialIDHash[:]), data, audit)
}

func (s *PasskeyService) BeginLogin(policeID string) (*protocol.CredentialAssertion, string, error) {
	policeID = strings.TrimSpace(policeID)
	if !policeIDPattern.MatchString(policeID) {
		return nil, "", invalidPoliceID()
	}
	// All well-formed IDs receive discoverable options, even when no account is linked.
	options, ceremony, err := s.web.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, "", err
	}
	state, err := s.signSession(passkeySession{Kind: "login", PoliceID: policeID, Ceremony: *ceremony})
	return options, state, err
}

func (s *PasskeyService) FinishLogin(ctx context.Context, state string, raw []byte) (AuthResult, error) {
	// The client only ever sees a generic 401. Each reason below is for the request log, so a failed sign-in can
	// be told apart (expired state, unknown account, no stored Passkey, rejected assertion).
	session, err := s.readSession(state, "login")
	if err != nil {
		return AuthResult{}, fmt.Errorf("passkey login: state cookie missing, expired or invalid: %w", apperror.ErrUnauthorized)
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(raw)
	if err != nil {
		return AuthResult{}, fmt.Errorf("passkey login: unreadable assertion: %v: %w", err, apperror.ErrUnauthorized)
	}
	user, err := s.users.FindUserByPoliceID(ctx, session.PoliceID)
	if errors.Is(err, apperror.ErrNotFound) {
		return AuthResult{}, fmt.Errorf("passkey login: no account has this Police ID: %w", apperror.ErrUnauthorized)
	}
	if err == nil && user.Role == model.RoleGuest {
		return AuthResult{}, fmt.Errorf("passkey login: Guest accounts cannot sign in: %w", apperror.ErrUnauthorized)
	}
	if err == nil && len(user.Passkey) == 0 {
		return AuthResult{}, fmt.Errorf("passkey login: this account has no registered Passkey: %w", apperror.ErrUnauthorized)
	}
	if err != nil {
		return AuthResult{}, err
	}
	var stored webauthn.Credential
	if err := json.Unmarshal(user.Passkey, &stored); err != nil {
		return AuthResult{}, fmt.Errorf("decode passkey: %w", err)
	}
	account := passkeyUser{User: user, credentials: []webauthn.Credential{stored}}
	_, credential, err := s.web.ValidatePasskeyLogin(func(rawID, handle []byte) (webauthn.User, error) {
		if !bytes.Equal(rawID, stored.ID) || !bytes.Equal(handle, account.WebAuthnID()) {
			return nil, apperror.ErrUnauthorized
		}
		return account, nil
	}, session.Ceremony, parsed)
	if err != nil {
		return AuthResult{}, fmt.Errorf("passkey login: assertion rejected (wrong credential for this account, or origin/RP ID mismatch): %v: %w", err, apperror.ErrUnauthorized)
	}
	if credential.Authenticator.CloneWarning {
		return AuthResult{}, fmt.Errorf("passkey login: authenticator counter did not advance (clone warning): %w", apperror.ErrUnauthorized)
	}
	data, err := json.Marshal(credential)
	if err != nil {
		return AuthResult{}, err
	}
	audit, err := newAudit(user, "auth.passkey_login", "user", user.UserID, "เข้าสู่ระบบด้วย Passkey", s.auth.now())
	if err != nil {
		return AuthResult{}, err
	}
	challenge := sha256.Sum256([]byte(session.Ceremony.Challenge))
	if err := s.users.RecordPasskeyLogin(ctx, user, data, hex.EncodeToString(challenge[:]), session.ExpiresAt.Time, audit); err != nil {
		if errors.Is(err, apperror.ErrConflict) {
			return AuthResult{}, fmt.Errorf("passkey login: account changed or challenge already used: %w", apperror.ErrUnauthorized)
		}
		return AuthResult{}, err
	}
	return s.auth.issue(user)
}

func (s *PasskeyService) signSession(session passkeySession) (string, error) {
	session.Issuer = jwtIssuer
	session.Audience = jwt.ClaimStrings{passkeyAudience}
	session.ExpiresAt = jwt.NewNumericDate(s.auth.now().Add(PasskeyTimeout))
	return jwt.NewWithClaims(jwt.SigningMethodHS256, session).SignedString(s.auth.jwtSecret)
}

func (s *PasskeyService) readSession(raw, kind string) (passkeySession, error) {
	var session passkeySession
	token, err := jwt.ParseWithClaims(raw, &session, func(_ *jwt.Token) (any, error) { return s.auth.jwtSecret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer(jwtIssuer),
		jwt.WithAudience(passkeyAudience), jwt.WithExpirationRequired(), jwt.WithTimeFunc(s.auth.now))
	if err != nil || !token.Valid || session.Kind != kind {
		return passkeySession{}, apperror.ErrUnauthorized
	}
	return session, nil
}

func invalidPoliceID() *apperror.ValidationError {
	return &apperror.ValidationError{Details: []apperror.FieldError{{Field: "policeId", Message: "must contain 1 to 64 digits"}}}
}
