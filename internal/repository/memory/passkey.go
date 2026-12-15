package memory

import (
	"bytes"
	"context"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
)

func (s *Store) FindUserByPoliceID(_ context.Context, policeID string) (model.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, user := range s.Users {
		if user.PoliceID == policeID {
			return user, nil
		}
	}
	return model.User{}, apperror.ErrNotFound
}

func (s *Store) RemovePasskey(_ context.Context, expected model.User, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[expected.UserID]
	if !ok || user.TokenVersion != expected.TokenVersion || user.PoliceID != expected.PoliceID ||
		len(user.Passkey) == 0 || !bytes.Equal(user.Passkey, expected.Passkey) {
		return apperror.ErrConflict
	}
	user.Passkey, user.PasskeyIDHash = nil, ""
	user.TokenVersion++
	user.UpdatedAt = audit.CreatedAt
	s.Users[user.UserID] = user
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) SetUserPoliceID(_ context.Context, expected model.User, policeID string, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[expected.UserID]
	if !ok || user.PoliceID != expected.PoliceID || user.TokenVersion != expected.TokenVersion {
		return apperror.ErrConflict
	}
	for _, item := range s.Users {
		if policeID != "" && item.PoliceID == policeID {
			return apperror.ErrConflict
		}
	}
	if user.PoliceID != "" {
		user.TokenVersion++
	}
	user.PoliceID = policeID
	user.Passkey = nil
	user.PasskeyIDHash = ""
	user.PasswordHash, user.PasswordExpiresAt = nil, nil
	user.UpdatedAt = audit.CreatedAt
	s.Users[user.UserID] = user
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) SavePasskey(_ context.Context, expected model.User, credentialIDHash string, credential []byte, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[expected.UserID]
	if !ok || user.TokenVersion != expected.TokenVersion || user.PoliceID != expected.PoliceID || len(user.Passkey) != 0 {
		return apperror.ErrConflict
	}
	for _, item := range s.Users {
		if item.PasskeyIDHash == credentialIDHash {
			return apperror.ErrConflict
		}
	}
	user.Passkey = credential
	user.PasskeyIDHash = credentialIDHash
	user.UpdatedAt = audit.CreatedAt
	s.Users[user.UserID] = user
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) RecordPasskeyLogin(_ context.Context, expected model.User, credential []byte, challenge string, expires time.Time, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[expected.UserID]
	if !ok || user.TokenVersion != expected.TokenVersion || user.PoliceID != expected.PoliceID || !bytes.Equal(user.Passkey, expected.Passkey) {
		return apperror.ErrConflict
	}
	if s.passkeyLogins == nil {
		s.passkeyLogins = make(map[string]time.Time)
	}
	for key, deadline := range s.passkeyLogins {
		if !audit.CreatedAt.Before(deadline) {
			delete(s.passkeyLogins, key)
		}
	}
	if _, found := s.passkeyLogins[challenge]; found {
		return apperror.ErrConflict
	}
	s.passkeyLogins[challenge] = expires
	user.Passkey = credential
	s.Users[user.UserID] = user
	s.Audits = append(s.Audits, audit)
	return nil
}
