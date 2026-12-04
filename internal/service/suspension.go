package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository"
)

type suspensionStore interface {
	repository.OptionRepository
	repository.SuspensionRepository
	FindMemberByID(context.Context, string) (model.PoliceMember, error)
	ListMemberPenalties(context.Context, string) ([]model.Penalty, error)
}

// systemActor is recorded on status changes that happen because time passed, not because someone clicked.
var systemActor = model.User{UserID: "system"}

// syncSuspensions makes member status follow the period of suspension penalties: a scheduled suspension is
// applied when it starts, and a member suspended by a penalty returns to their earlier status once no suspension
// penalty is active (expired or pardoned). Like the yellow-card counts, it runs when member data is read, so no
// background job is needed. A permanent suspension stays active until it is pardoned.
func syncSuspensions(ctx context.Context, repo suspensionStore, now time.Time) error {
	due, err := repo.ListDueSuspensions(ctx, now)
	if err != nil {
		return err
	}
	for _, penalty := range due {
		if penalty.IsActive(now) {
			if _, err := suspendMember(ctx, repo, systemActor, penalty.MemberID, "ถึงวันเริ่มพักราชการ", now); err != nil {
				return err
			}
		}
		if err := repo.ClearSuspensionPending(ctx, penalty.PenaltyID); err != nil {
			return err
		}
	}
	members, err := repo.ListPenaltySuspendedMembers(ctx)
	if err != nil {
		return err
	}
	for _, member := range members {
		penalties, err := repo.ListMemberPenalties(ctx, member.MemberID)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(penalties, func(p model.Penalty) bool { return p.IsSuspension() && p.IsActive(now) }) {
			continue
		}
		audit, err := newAudit(systemActor, "member.status_changed", "police_member", member.MemberID, fmt.Sprintf("คืนสถานะ %s เป็น %s เนื่องจากพ้นกำหนดหรือได้รับอภัยโทษพักราชการแล้ว", member.PoliceID, member.SuspendedFrom), now)
		if err != nil {
			return err
		}
		if err := repo.RestoreMemberWithAudit(ctx, member.MemberID, member.SuspendedFrom, now, audit); err != nil && !errors.Is(err, apperror.ErrConflict) {
			return err
		}
	}
	return nil
}

// suspendMember applies the legacy rule that a suspension penalty moves a working member to พักราชการ. It never
// overrides a dismissal or a status the Owner marked as having left service, and leaves an existing suspension as
// it is. It reports whether the status changed.
func suspendMember(ctx context.Context, repo suspensionStore, actor model.User, memberID, why string, now time.Time) (bool, error) {
	member, err := repo.FindMemberByID(ctx, memberID)
	if errors.Is(err, apperror.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	working, err := worksLikeActive(ctx, repo, member.EmploymentStatus)
	if err != nil || !working {
		return false, err
	}
	audit, err := newAudit(actor, "member.status_changed", "police_member", member.MemberID, fmt.Sprintf("ปรับสถานะ %s เป็น %s %s", member.PoliceID, model.EmploymentSuspended, why), now)
	if err != nil {
		return false, err
	}
	err = repo.SuspendMemberWithAudit(ctx, member.MemberID, member.EmploymentStatus, now, audit)
	if errors.Is(err, apperror.ErrConflict) {
		return false, nil
	}
	return err == nil, err
}
