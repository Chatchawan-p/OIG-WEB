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
