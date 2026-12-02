package mongo

import (
	"context"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
	"go.mongodb.org/mongo-driver/bson"
)

func (s *Store) FindRolePermissions(ctx context.Context, role model.Role) (model.RolePermissions, error) {
	var item model.RolePermissions
	err := s.db.Collection("role_permissions").FindOne(ctx, bson.M{"_id": role}).Decode(&item)
	return item, mapError(err)
}

func (s *Store) SaveRolePermissionsWithAudit(ctx context.Context, item model.RolePermissions, revision int64, audit model.AuditLog) error {
	return s.db.WithTransaction(ctx, func(tx context.Context) error {
		collection := s.db.Collection("role_permissions")
		if revision == 0 {
			if _, err := collection.InsertOne(tx, item); err != nil {
				return mapError(err)
			}
		} else {
			result, err := collection.ReplaceOne(tx, bson.M{"_id": item.Role, "revision": revision}, item)
			if err != nil {
				return mapError(err)
			}
			if result.MatchedCount == 0 {
				return apperror.ErrConflict
			}
		}
		_, err := s.audits().InsertOne(tx, audit)
		return mapError(err)
	})
}
