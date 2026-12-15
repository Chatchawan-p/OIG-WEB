package mongo

import (
	"context"
	"time"

	"github.com/oig-police/oig-web/internal/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (s *Store) SavePassword(ctx context.Context, user model.User, hash []byte, audit model.AuditLog) error {
	filter := loginUserFilter(user)
	filter["password_hash"] = nil
	// Choosing a password also ends any temporary one: the new password does not expire.
	update := bson.M{"$set": bson.M{"password_hash": hash, "updated_at": audit.CreatedAt}, "$unset": bson.M{"password_expires_at": ""}}
	if len(user.PasswordHash) != 0 {
		filter["password_hash"] = user.PasswordHash
		update["$inc"] = bson.M{"token_version": 1}
	}
	return s.updateLoginUserWithAudit(ctx, filter, update, audit)
}

func (s *Store) SaveTemporaryPassword(ctx context.Context, target model.User, hash []byte, expiresAt time.Time, audit model.AuditLog) error {
	filter := loginUserFilter(target)
	filter["deactivated_at"] = nil
	filter["password_hash"] = nil
	if len(target.PasswordHash) != 0 {
		filter["password_hash"] = target.PasswordHash
	}
	// The account's open sessions end with the old password.
	update := bson.M{
		"$set": bson.M{"password_hash": hash, "password_expires_at": expiresAt, "updated_at": audit.CreatedAt},
		"$inc": bson.M{"token_version": 1},
	}
	return s.updateLoginUserWithAudit(ctx, filter, update, audit)
}

func (s *Store) UsePasswordAttempt(ctx context.Context, bucket string, expires time.Time, limit int) (bool, error) {
	collection := s.db.Collection("password_attempts")
	filter := bson.M{"_id": bucket, "attempts": bson.M{"$lt": limit}}
	update := bson.M{"$inc": bson.M{"attempts": 1}, "$setOnInsert": bson.M{"expires_at": expires}}
	result, err := collection.UpdateOne(ctx, filter, update, options.Update().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) {
		// The bucket already exists. Retry atomically without trying to create it.
		result, err = collection.UpdateOne(ctx, filter, update)
	}
	if err != nil {
		return false, err
	}
	return result.MatchedCount != 0 || result.UpsertedCount != 0, nil
}
