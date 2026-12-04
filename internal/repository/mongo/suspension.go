package mongo

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
)

func (s *Store) SuspendMemberWithAudit(ctx context.Context, memberID, from string, now time.Time, audit model.AuditLog) error {
	return s.changeSuspension(ctx,
		bson.M{"member_id": memberID, "deleted_at": nil, "employment_status": from},
		bson.M{"$set": bson.M{"employment_status": model.EmploymentSuspended, "suspended_from": from, "updated_at": now}}, audit)
}

func (s *Store) RestoreMemberWithAudit(ctx context.Context, memberID, to string, now time.Time, audit model.AuditLog) error {
	return s.changeSuspension(ctx,
		bson.M{"member_id": memberID, "deleted_at": nil, "employment_status": model.EmploymentSuspended, "suspended_from": to},
		bson.M{"$set": bson.M{"employment_status": to, "updated_at": now}, "$unset": bson.M{"suspended_from": ""}}, audit)
}

// changeSuspension updates one member only when it is still in the expected state, so two requests that see the
// same expired suspension write one change and one audit record.
func (s *Store) changeSuspension(ctx context.Context, filter, update bson.M, audit model.AuditLog) error {
	return s.db.WithTransaction(ctx, func(tx context.Context) error {
		result, err := s.members().UpdateOne(tx, filter, update)
		if err != nil {
			return mapError(err)
		}
		if result.MatchedCount == 0 {
			return apperror.ErrConflict
		}
		_, err = s.audits().InsertOne(tx, audit)
		return mapError(err)
	})
}

func (s *Store) ListPenaltySuspendedMembers(ctx context.Context) ([]model.PoliceMember, error) {
	cursor, err := s.members().Find(ctx, bson.M{"deleted_at": nil, "employment_status": model.EmploymentSuspended, "suspended_from": bson.M{"$gt": ""}})
	if err != nil {
		return nil, err
	}
	var members []model.PoliceMember
	return members, cursor.All(ctx, &members)
}

func (s *Store) ListDueSuspensions(ctx context.Context, now time.Time) ([]model.Penalty, error) {
	cursor, err := s.penalties().Find(ctx, bson.M{"suspension_pending": true, "pardoned_at": nil, "starts_at": bson.M{"$lte": now}})
	if err != nil {
		return nil, err
	}
	var penalties []model.Penalty
	return penalties, cursor.All(ctx, &penalties)
}

func (s *Store) ClearSuspensionPending(ctx context.Context, penaltyID string) error {
	_, err := s.penalties().UpdateOne(ctx, bson.M{"penalty_id": penaltyID}, bson.M{"$unset": bson.M{"suspension_pending": ""}})
	return mapError(err)
}
