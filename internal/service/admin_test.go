package service

import (
	"context"
	"errors"
	"testing"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository/memory"
)

func TestUserRoleChangeUsesHierarchyAndCreatesAudit(t *testing.T) {
	store := memory.New()
	owner := ownerUser()
	target := model.User{UserID: "usr_target", Role: model.RoleAdmin}
	store.SeedUsers(owner, target)
	service := NewAdminService(store, authz.New(), fixedTime)
	updated, err := service.UpdateUserRole(context.Background(), owner, target.UserID, string(model.RoleScreener))
	if err != nil {
		t.Fatalf("UpdateUserRole() error = %v", err)
	}
	if updated.Role != model.RoleScreener || updated.TokenVersion != 0 || len(store.Audits) != 1 {
		t.Fatalf("unexpected update: %#v audits=%#v", updated, store.Audits)
	}
}

func TestUserRoleChangePreventsEscalationAndSelfChange(t *testing.T) {
	store := memory.New()
	admin := model.User{UserID: "usr_admin", Role: model.RoleAdmin}
	store.SeedUsers(admin)
	service := NewAdminService(store, authz.New(), fixedTime)
	_, err := service.UpdateUserRole(context.Background(), admin, admin.UserID, string(model.RoleOwner))
	if !errors.Is(err, apperror.ErrForbidden) {
		t.Fatalf("UpdateUserRole() error = %v", err)
	}
}

func TestOwnerCanRenameOwnAccount(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	owner := ownerUser()
	owner.DisplayName = "Original"
	owner.TokenVersion = 3
	store.SeedUsers(owner)
	admin := NewAdminService(store, authz.New(), fixedTime)

	for _, role := range []model.Role{model.RoleScreener, model.RoleAdmin} {
		actor := model.User{UserID: "usr_other", Role: role}
		if _, err := admin.RenameUser(ctx, actor, owner.UserID, "New name"); !errors.Is(err, apperror.ErrForbidden) {
			t.Fatalf("%s could rename the owner: %v", role, err)
		}
	}
	if _, err := admin.RenameUser(ctx, owner, owner.UserID, " "); err == nil {
		t.Fatal("empty display name was accepted")
	}
	updated, err := admin.RenameUser(ctx, owner, owner.UserID, " ชื่อบัญชีใหม่ ")
	if err != nil || updated.DisplayName != "ชื่อบัญชีใหม่" || updated.Role != model.RoleOwner || updated.TokenVersion != 3 || !updated.DisplayNameManaged {
		t.Fatalf("unexpected renamed account %+v, error %v", updated, err)
	}
	if _, err := admin.RenameUser(ctx, owner, owner.UserID, updated.DisplayName); err != nil {
		t.Fatal(err)
	}
	if len(store.Audits) != 1 || store.Audits[0].Action != "user.name_changed" || store.Audits[0].ActorID != owner.UserID {
		t.Fatalf("rename audits = %+v", store.Audits)
	}
}

func TestCreateUserWithPoliceID(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	admin := NewAdminService(store, authz.New(), fixedTime)
	owner := ownerUser()
	command := CreateUserCommand{DiscordID: "100000000000000001", Role: "Admin", DisplayName: " เจ้าหน้าที่ทดสอบ ", PoliceID: " 0012 "}
	screener := model.User{UserID: "usr_screener", Role: model.RoleScreener}
	if _, err := admin.CreateUser(ctx, screener, command); !errors.Is(err, apperror.ErrForbidden) {
		t.Fatalf("Screener creation with Police ID returned %v", err)
	}
	created, err := admin.CreateUser(ctx, owner, command)
	if err != nil {
		t.Fatal(err)
	}
	linked, err := store.FindUserByPoliceID(ctx, "0012")
	if err != nil || linked.UserID != created.UserID || linked.DisplayName != "เจ้าหน้าที่ทดสอบ" || linked.DiscordID != command.DiscordID {
		t.Fatalf("linked login user = %+v, %v", linked, err)
	}
	command.DiscordID = "100000000000000002"
	if _, err := admin.CreateUser(ctx, owner, command); !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("duplicate Police ID returned %v", err)
	}
	command.PoliceID = "invalid"
	var validation *apperror.ValidationError
	if _, err := admin.CreateUser(ctx, owner, command); !errors.As(err, &validation) || validation.Details[0].Field != "policeId" {
		t.Fatalf("invalid Police ID returned %v", err)
	}
	if _, err := store.FindUserByDiscordID(ctx, command.DiscordID); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("a failed creation left behind a user: %v", err)
	}
	if len(store.Audits) != 1 || store.Audits[0].ActorID != owner.UserID || store.Audits[0].ResourceID != created.UserID {
		t.Fatalf("unexpected creation audit: %+v", store.Audits)
	}
}

func TestCatalogWriteRestrictionAtServiceBoundary(t *testing.T) {
	store := memory.New()
	service := NewAdminService(store, authz.New(), fixedTime)
	_, err := service.CreateRule(context.Background(), model.User{UserID: "s", Role: model.RoleScreener}, RuleCommand{Name: "Rule", Category: "Conduct"})
	if !errors.Is(err, apperror.ErrForbidden) {
		t.Fatalf("CreateRule() error = %v", err)
	}
}
