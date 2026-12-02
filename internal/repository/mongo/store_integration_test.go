//go:build integration

package mongo

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	database "github.com/oig-police/oig-web/internal/database/mongodb"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository"
)

func TestStoreMemberLifecycleIntegration(t *testing.T) {
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		t.Skip("TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	databaseName := "oig_integration_" + time.Now().UTC().Format("20060102_150405_000000000")
	db, err := database.Connect(ctx, uri, databaseName)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Disconnect(context.Background())
	defer db.Collection("police_members").Database().Drop(context.Background())
	if err := db.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	store := New(db)
	now := time.Now().UTC()
	member := model.PoliceMember{MemberID: "mem_integration", PoliceID: "P-INTEGRATION", Generation: 1, FullName: "Integration Officer", EmploymentStatus: "รับราชการ", CreatedAt: now, UpdatedAt: now}
	audit := model.AuditLog{AuditID: "aud_integration", ActorID: "usr_test", Action: "member.created", ResourceType: "police_member", ResourceID: member.MemberID, CreatedAt: now}
	if err := store.CreateMemberWithAudit(ctx, member, audit); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.FindMemberByPoliceID(ctx, member.PoliceID)
	if err != nil || loaded.MemberID != member.MemberID {
		t.Fatalf("FindMemberByPoliceID() = %#v, %v", loaded, err)
	}
	member.MemberID = "mem_duplicate"
	audit.AuditID = "aud_duplicate"
	err = store.CreateMemberWithAudit(ctx, member, audit)
	if !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("duplicate error = %v", err)
	}
}

// TestAuditRetentionIndexIntegration needs a disposable MongoDB (TEST_MONGO_URI); never point it at production.
func TestAuditRetentionIndexIntegration(t *testing.T) {
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		t.Skip("TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := database.Connect(ctx, uri, "oig_integration_audit_"+time.Now().UTC().Format("20060102_150405_000000000"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Disconnect(context.Background())
	defer db.Collection("audit_logs").Database().Drop(context.Background())
	if err := db.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	expiry := func() (int32, bool) {
		cursor, err := db.Collection("audit_logs").Indexes().List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var found []struct {
			Name   string `bson:"name"`
			Expire int32  `bson:"expireAfterSeconds"`
		}
		if err := cursor.All(ctx, &found); err != nil {
			t.Fatal(err)
		}
		for _, index := range found {
			if index.Name == "ttl_audit_logs_created" {
				return index.Expire, true
			}
		}
		return 0, false
	}
	for _, step := range []struct {
		days    int
		seconds int32
		present bool
	}{{365, 365 * 86400, true}, {365, 365 * 86400, true}, {90, 90 * 86400, true}, {0, 0, false}} {
		if err := db.EnsureAuditRetention(ctx, step.days); err != nil {
			t.Fatalf("EnsureAuditRetention(%d): %v", step.days, err)
		}
		if seconds, present := expiry(); present != step.present || seconds != step.seconds {
			t.Fatalf("after %d days: expire=%d present=%v", step.days, seconds, present)
		}
	}
}

// TestUserDeactivationIntegration needs a disposable MongoDB (TEST_MONGO_URI); never point it at production.
func TestUserDeactivationIntegration(t *testing.T) {
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		t.Skip("TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := database.Connect(ctx, uri, "oig_integration_users_"+time.Now().UTC().Format("20060102_150405_000000000"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Disconnect(context.Background())
	defer db.Collection("users").Database().Drop(context.Background())
	if err := db.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	store := New(db)
	now := time.Now().UTC()
	user := model.User{UserID: "usr_closed", DiscordID: "100000000000000001", DisplayName: "Closed", PoliceID: "0012", PasswordHash: []byte("h"), Passkey: []byte("k"), PasskeyIDHash: "kid", Role: model.RoleAdmin, TokenVersion: 2, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateUserWithAudit(ctx, user, model.AuditLog{AuditID: "aud_1", ActorID: "usr_x", Action: "user.created", ResourceType: "user", ResourceID: user.UserID, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	// A stale copy (wrong token version) must not close the account.
	stale := user
	stale.TokenVersion = 1
	if err := store.DeactivateUserWithAudit(ctx, stale, now, model.AuditLog{AuditID: "aud_2", CreatedAt: now}); !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("stale deactivate = %v", err)
	}
	if err := store.DeactivateUserWithAudit(ctx, user, now, model.AuditLog{AuditID: "aud_3", ActorID: "usr_x", Action: "user.deactivated", ResourceType: "user", ResourceID: user.UserID, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	closed, err := store.FindUserByID(ctx, user.UserID)
	if err != nil || closed.Active() || closed.PoliceID != "" || closed.PasswordHash != nil || closed.Passkey != nil || closed.PasskeyIDHash != "" || closed.TokenVersion != 3 || closed.DiscordID != user.DiscordID {
		t.Fatalf("closed = %+v, %v", closed, err)
	}
	if _, err := store.FindUserByPoliceID(ctx, "0012"); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("closed account found by Police ID: %v", err)
	}
	// The freed Police ID can be used by another account, and the closed one reopens without it.
	other := model.User{UserID: "usr_other", DiscordID: "100000000000000002", PoliceID: "0012", Role: model.RoleGuest, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateUserWithAudit(ctx, other, model.AuditLog{AuditID: "aud_4", CreatedAt: now}); err != nil {
		t.Fatalf("freed Police ID could not be reused: %v", err)
	}
	reopened, err := store.ReactivateUserWithAudit(ctx, user.UserID, repository.UserReactivation{Role: model.RoleGuest}, now, model.AuditLog{AuditID: "aud_5", CreatedAt: now})
	if err != nil || !reopened.Active() || reopened.Role != model.RoleGuest || reopened.TokenVersion != 4 || reopened.DisplayName != "Closed" {
		t.Fatalf("reopened = %+v, %v", reopened, err)
	}
	if _, err := store.ReactivateUserWithAudit(ctx, user.UserID, repository.UserReactivation{Role: model.RoleGuest}, now, model.AuditLog{AuditID: "aud_6", CreatedAt: now}); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("reopening an active account = %v", err)
	}
}
