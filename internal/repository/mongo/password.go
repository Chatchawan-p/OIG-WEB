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
	update := bson.M{"$set": bson.M{"password_hash": hash, "updated_at": audit.CreatedAt}}
	if len(user.PasswordHash) != 0 {
		filter["password_hash"] = user.PasswordHash
		update["$inc"] = bson.M{"token_version": 1}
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
