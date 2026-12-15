package mongo

import (
	"context"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
	"go.mongodb.org/mongo-driver/bson"
)

func (s *Store) FindUserByPoliceID(ctx context.Context, policeID string) (model.User, error) {
	var user model.User
	err := s.users().FindOne(ctx, bson.M{"police_id": policeID}).Decode(&user)
	return user, mapError(err)
}

func (s *Store) SetUserPoliceID(ctx context.Context, user model.User, policeID string, audit model.AuditLog) error {
	set := bson.M{"updated_at": audit.CreatedAt}
	unset := bson.M{"passkey": "", "passkey_id_hash": "", "password_hash": "", "password_expires_at": ""}
	if policeID == "" {
		unset["police_id"] = ""
	} else {
		set["police_id"] = policeID
	}
	update := bson.M{"$set": set, "$unset": unset}
	if user.PoliceID != "" {
		update["$inc"] = bson.M{"token_version": 1}
	}
	return s.updateLoginUserWithAudit(ctx, loginUserFilter(user), update, audit)
}

func (s *Store) SavePasskey(ctx context.Context, user model.User, credentialIDHash string, credential []byte, audit model.AuditLog) error {
	filter := loginUserFilter(user)
	filter["passkey"] = nil
	update := bson.M{"$set": bson.M{"passkey": credential, "passkey_id_hash": credentialIDHash, "updated_at": audit.CreatedAt}}
	return s.updateLoginUserWithAudit(ctx, filter, update, audit)
}

func (s *Store) RecordPasskeyLogin(ctx context.Context, user model.User, credential []byte, challenge string, expires time.Time, audit model.AuditLog) error {
	// Consume the verified challenge before recording the login. A failed write requires a fresh challenge.
	_, err := s.db.Collection("passkey_logins").InsertOne(ctx, bson.M{"_id": challenge, "expires_at": expires})
	if err != nil {
		return mapError(err)
	}
	filter := loginUserFilter(user)
	filter["passkey"] = user.Passkey
	return s.updateLoginUserWithAudit(ctx, filter, bson.M{"$set": bson.M{"passkey": credential}}, audit)
}

func (s *Store) RemovePasskey(ctx context.Context, user model.User, audit model.AuditLog) error {
	filter := loginUserFilter(user)
	filter["passkey"] = user.Passkey
	update := bson.M{
		"$set":   bson.M{"updated_at": audit.CreatedAt},
		"$unset": bson.M{"passkey": "", "passkey_id_hash": ""},
		"$inc":   bson.M{"token_version": 1},
	}
	return s.updateLoginUserWithAudit(ctx, filter, update, audit)
}

func loginUserFilter(user model.User) bson.M {
	filter := bson.M{"user_id": user.UserID, "token_version": user.TokenVersion, "police_id": user.PoliceID}
	if user.PoliceID == "" {
		filter["police_id"] = bson.M{"$in": bson.A{nil, ""}}
	}
	return filter
}

func (s *Store) updateLoginUserWithAudit(ctx context.Context, filter, update bson.M, audit model.AuditLog) error {
	return s.db.WithTransaction(ctx, func(tx context.Context) error {
		result, err := s.users().UpdateOne(tx, filter, update)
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
