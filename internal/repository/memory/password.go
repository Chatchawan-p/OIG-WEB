package memory

import (
	"bytes"
	"context"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
)

func (s *Store) SavePassword(_ context.Context, expected model.User, hash []byte, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[expected.UserID]
	if !ok || user.TokenVersion != expected.TokenVersion || user.PoliceID != expected.PoliceID ||
		!bytes.Equal(user.PasswordHash, expected.PasswordHash) {
		return apperror.ErrConflict
	}
	if len(user.PasswordHash) != 0 {
		user.TokenVersion++
	}
	user.PasswordHash = hash
	user.PasswordExpiresAt = nil
	user.UpdatedAt = audit.CreatedAt
	s.Users[user.UserID] = user
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) SaveTemporaryPassword(_ context.Context, expected model.User, hash []byte, expiresAt time.Time, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[expected.UserID]
	if !ok || !user.Active() || user.TokenVersion != expected.TokenVersion || user.PoliceID != expected.PoliceID ||
		!bytes.Equal(user.PasswordHash, expected.PasswordHash) {
		return apperror.ErrConflict
	}
	user.TokenVersion++
	user.PasswordHash = hash
	user.PasswordExpiresAt = &expiresAt
	user.UpdatedAt = audit.CreatedAt
	s.Users[user.UserID] = user
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) UsePasswordAttempt(_ context.Context, bucket string, _ time.Time, limit int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.passwordAttempts == nil {
		s.passwordAttempts = make(map[string]int)
	}
	if s.passwordAttempts[bucket] >= limit {
		return false, nil
	}
	s.passwordAttempts[bucket]++
	return true, nil
}
