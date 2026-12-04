package memory

import (
	"context"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
)

func (s *Store) SuspendMemberWithAudit(_ context.Context, memberID, from string, now time.Time, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	member, ok := s.Members[memberID]
	if !ok || member.DeletedAt != nil || member.EmploymentStatus != from {
		return apperror.ErrConflict
	}
	member.EmploymentStatus, member.SuspendedFrom, member.UpdatedAt = model.EmploymentSuspended, from, now
	s.Members[memberID] = member
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) RestoreMemberWithAudit(_ context.Context, memberID, to string, now time.Time, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	member, ok := s.Members[memberID]
	if !ok || member.DeletedAt != nil || member.EmploymentStatus != model.EmploymentSuspended || member.SuspendedFrom != to {
		return apperror.ErrConflict
	}
	member.EmploymentStatus, member.SuspendedFrom, member.UpdatedAt = to, "", now
	s.Members[memberID] = member
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) ListPenaltySuspendedMembers(_ context.Context) ([]model.PoliceMember, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var members []model.PoliceMember
	for _, member := range s.Members {
		if member.DeletedAt == nil && member.EmploymentStatus == model.EmploymentSuspended && member.SuspendedFrom != "" {
			members = append(members, member)
		}
	}
	return members, nil
}

func (s *Store) ListDueSuspensions(_ context.Context, now time.Time) ([]model.Penalty, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var penalties []model.Penalty
	for _, penalty := range s.Penalties {
		if penalty.SuspensionPending && penalty.PardonedAt == nil && penalty.StartsAt != nil && !penalty.StartsAt.After(now) {
			penalties = append(penalties, penalty)
		}
	}
	return penalties, nil
}

func (s *Store) ClearSuspensionPending(_ context.Context, penaltyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if penalty, ok := s.Penalties[penaltyID]; ok {
		penalty.SuspensionPending = false
		s.Penalties[penaltyID] = penalty
	}
	return nil
}
