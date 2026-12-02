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

func TestOwnerClosesAndReopensAccounts(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	owner := ownerUser()
	otherOwner := model.User{UserID: "usr_owner2", Role: model.RoleOwner}
	admin := model.User{UserID: "usr_admin", DiscordID: "100000000000000001", DisplayName: "Admin A", PoliceID: "0012", PasswordHash: []byte("hash"), Passkey: []byte("key"), PasskeyIDHash: "kid", Role: model.RoleAdmin, TokenVersion: 4}
	screener := model.User{UserID: "usr_screener", Role: model.RoleScreener}
	store.SeedUsers(owner, otherOwner, admin, screener)
	service := NewAdminService(store, authz.New(), fixedTime)

	// Only an Owner can close an account, never an Owner's, never one's own.
	for _, actor := range []model.User{admin, screener} {
		if err := service.DeactivateUser(ctx, actor, screener.UserID); !errors.Is(err, apperror.ErrForbidden) {
			t.Fatalf("%s closed an account: %v", actor.Role, err)
		}
	}
	for _, target := range []string{owner.UserID, otherOwner.UserID} {
		if err := service.DeactivateUser(ctx, owner, target); !errors.Is(err, apperror.ErrForbidden) {
			t.Fatalf("an Owner account %s was closable: %v", target, err)
		}
	}
	if err := service.DeactivateUser(ctx, owner, "usr_missing"); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("unknown account returned %v", err)
	}

	if err := service.DeactivateUser(ctx, owner, admin.UserID); err != nil {
		t.Fatal(err)
	}
	closed, _ := store.FindUserByID(ctx, admin.UserID)
	if closed.Active() || closed.PoliceID != "" || closed.PasswordHash != nil || closed.Passkey != nil || closed.PasskeyIDHash != "" ||
		closed.TokenVersion != 5 || closed.DiscordID != admin.DiscordID || closed.DisplayName != "Admin A" {
		t.Fatalf("closed account = %+v", closed)
	}
	if _, err := store.FindUserByPoliceID(ctx, "0012"); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("the closed account can still be found by Police ID: %v", err)
	}
	if last := store.Audits[len(store.Audits)-1]; last.Action != "user.deactivated" || last.ActorID != owner.UserID || last.ResourceID != admin.UserID {
		t.Fatalf("close audit = %+v", last)
	}
	// Closing twice, changing the role or renaming a closed account all report it as gone.
	if err := service.DeactivateUser(ctx, owner, admin.UserID); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("closing twice returned %v", err)
	}
	if _, err := service.UpdateUserRole(ctx, owner, admin.UserID, "Guest"); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("role change on a closed account returned %v", err)
	}
	if _, err := service.RenameUser(ctx, owner, admin.UserID, "X"); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("rename of a closed account returned %v", err)
	}

	// Adding the same Discord ID opens the same account again (Owner only), without credentials.
	command := CreateUserCommand{DiscordID: admin.DiscordID, Role: "Screener"}
	if _, err := service.CreateUser(ctx, model.User{UserID: "usr_adm2", Role: model.RoleAdmin}, CreateUserCommand{DiscordID: admin.DiscordID, Role: "Guest"}); !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("an Admin opened a closed account: %v", err)
	}
	reopened, err := service.CreateUser(ctx, owner, command)
	if err != nil || reopened.UserID != admin.UserID || !reopened.Active() || reopened.Role != model.RoleScreener || reopened.DisplayName != "Admin A" || reopened.PoliceID != "" || reopened.TokenVersion != 6 {
		t.Fatalf("reopened account = %+v, %v", reopened, err)
	}
	if last := store.Audits[len(store.Audits)-1]; last.Action != "user.reactivated" || last.ResourceID != admin.UserID {
		t.Fatalf("reopen audit = %+v", last)
	}
	// An active account cannot be "reopened", and the explicit reopen defaults to Guest.
	if _, err := service.ReactivateUser(ctx, owner, admin.UserID, ""); !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("reopening an active account returned %v", err)
	}
	if err := service.DeactivateUser(ctx, owner, admin.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReactivateUser(ctx, model.User{UserID: "usr_adm2", Role: model.RoleAdmin}, admin.UserID, ""); !errors.Is(err, apperror.ErrForbidden) {
		t.Fatalf("an Admin reopened an account: %v", err)
	}
	if _, err := service.ReactivateUser(ctx, owner, admin.UserID, "Owner"); err == nil {
		t.Fatal("an account was reopened as Owner")
	}
	back, err := service.ReactivateUser(ctx, owner, admin.UserID, "")
	if err != nil || back.Role != model.RoleGuest || !back.Active() {
		t.Fatalf("default reopen = %+v, %v", back, err)
	}
}
