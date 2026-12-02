package service

import (
	"context"
	"errors"
	"testing"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository"
	"github.com/oig-police/oig-web/internal/repository/memory"
)

func announcementFixture() (*AdminService, *memory.Store) {
	store := memory.New()
	return NewAdminService(store, authz.New(), fixedTime), store
}

func TestAnnouncementLifecycleIsOwnerOnlyAndServerAttributed(t *testing.T) {
	service, store := announcementFixture()
	owner := model.User{UserID: "usr_owner", DisplayName: "Inspector", Role: model.RoleOwner}
	admin := model.User{UserID: "usr_admin", Role: model.RoleAdmin}
	command := AnnouncementCommand{Title: " Training ", Content: "Details", ImageURLs: []string{"https://example.com/a.png", "https://example.com/a.png"}}

	if _, err := service.CreateAnnouncement(context.Background(), admin, command); !errors.Is(err, apperror.ErrForbidden) {
		t.Fatalf("Admin Create() error = %v, want forbidden", err)
	}
	item, err := service.CreateAnnouncement(context.Background(), owner, command)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if item.Title != "Training" || item.AuthorID != owner.UserID || item.AuthorName != "Inspector" || item.AuthorRole != model.RoleOwner || len(item.ImageURLs) != 1 {
		t.Fatalf("unexpected announcement: %#v", item)
	}
	items, total, err := service.ListAnnouncements(context.Background(), admin, repository.Page{Number: 1, Limit: 10})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("List() = %#v, %d, %v", items, total, err)
	}
	if err := service.DeleteAnnouncement(context.Background(), admin, item.AnnouncementID); !errors.Is(err, apperror.ErrForbidden) {
		t.Fatalf("Admin Delete() error = %v, want forbidden", err)
	}
	if err := service.DeleteAnnouncement(context.Background(), owner, item.AnnouncementID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if err := service.DeleteAnnouncement(context.Background(), owner, item.AnnouncementID); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("second Delete() error = %v, want not found", err)
	}
	if len(store.Audits) != 2 {
		t.Fatalf("audits = %d, want 2 (create, delete)", len(store.Audits))
	}
}

func TestAnnouncementValidationRejectsUnsafeImageURLs(t *testing.T) {
	service, _ := announcementFixture()
	owner := model.User{UserID: "usr_owner", Role: model.RoleOwner}
	for _, bad := range []string{"javascript:alert(1)", "data:image/png;base64,AAAA", "/relative.png", "https://user:pw@example.com/a.png"} {
		_, err := service.CreateAnnouncement(context.Background(), owner, AnnouncementCommand{Title: "T", ImageURLs: []string{bad}})
		var validation *apperror.ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("image %q error = %v, want validation error", bad, err)
		}
	}
	if _, err := service.CreateAnnouncement(context.Background(), owner, AnnouncementCommand{}); err == nil {
		t.Fatal("empty title must be rejected")
	}
}

func TestDepartmentsIncludeLegacyDefaultsWithoutDuplicates(t *testing.T) {
	service, store := announcementFixture()
	store.SeedMembers(
		model.PoliceMember{MemberID: "m1", PoliceID: "P1", Department: DefaultDepartments[0]},
		model.PoliceMember{MemberID: "m2", PoliceID: "P2", Department: "Custom"},
	)
	items, err := service.Departments(context.Background(), model.User{UserID: "u", Role: model.RoleScreener})
	if err != nil || len(items) != len(DefaultDepartments)+1 || items[0] != DefaultDepartments[0] || items[len(items)-1] != "Custom" {
		t.Fatalf("Departments() = %#v, %v, want every default + Custom", items, err)
	}
}

func TestCreateUserFollowsRoleHierarchy(t *testing.T) {
	service, store := announcementFixture()
	owner := model.User{UserID: "usr_owner", Role: model.RoleOwner}
	screener := model.User{UserID: "usr_screener", Role: model.RoleScreener}
	admin := model.User{UserID: "usr_admin", Role: model.RoleAdmin}
	const id = "123456789012345678"

	created, err := service.CreateUser(context.Background(), owner, CreateUserCommand{DiscordID: id, Role: "Admin"})
	if err != nil {
		t.Fatalf("Owner CreateUser() error = %v", err)
	}
	if created.Role != model.RoleAdmin || created.DisplayName != "User ID: "+id || created.TokenVersion != 0 || len(store.Audits) != 1 {
		t.Fatalf("unexpected user or audit: %#v audits=%d", created, len(store.Audits))
	}
	if _, err := service.CreateUser(context.Background(), owner, CreateUserCommand{DiscordID: id, Role: "Guest"}); !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("duplicate Discord ID error = %v, want conflict", err)
	}
	cases := []struct {
		name    string
		actor   model.User
		id      string
		role    string
		wantErr error
	}{
		{"owner role is never assignable", owner, "223456789012345678", "Owner", apperror.ErrForbidden},
		{"admin cannot create screener", admin, "323456789012345678", "Screener", apperror.ErrForbidden},
		{"screener cannot manage users", screener, "423456789012345678", "Guest", apperror.ErrForbidden},
		{"admin can create admin", admin, "523456789012345678", "Admin", nil},
	}
	for _, tt := range cases {
		_, err := service.CreateUser(context.Background(), tt.actor, CreateUserCommand{DiscordID: tt.id, Role: tt.role})
		if tt.wantErr == nil && err != nil || tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
			t.Fatalf("%s: error = %v, want %v", tt.name, err, tt.wantErr)
		}
	}
	for _, badID := range []string{"", "abc", "12345", "1234567890123456789012"} {
		var validation *apperror.ValidationError
		if _, err := service.CreateUser(context.Background(), owner, CreateUserCommand{DiscordID: badID, Role: "Admin"}); !errors.As(err, &validation) {
			t.Fatalf("Discord ID %q error = %v, want validation error", badID, err)
		}
	}
}

func TestLoginSyncsAvatarAndReplacesOnlyPlaceholderNames(t *testing.T) {
	store := memory.New()
	store.SeedUsers(
		model.User{UserID: "usr_new", DiscordID: "111", DisplayName: "User ID: 111", Role: model.RoleAdmin},
		model.User{UserID: "usr_named", DiscordID: "222", DisplayName: "Chosen Name", Role: model.RoleAdmin},
	)
	auth := &AuthService{users: store, now: fixedTime}

	synced := auth.syncProfile(context.Background(), store.Users["usr_new"], DiscordIdentity{ID: "111", Username: "realname", Avatar: "abc"})
	if synced.DisplayName != "realname" || synced.AvatarURL != "https://cdn.discordapp.com/avatars/111/abc.png" || store.Users["usr_new"].DisplayName != "realname" {
		t.Fatalf("placeholder not replaced: %#v", synced)
	}
	kept := auth.syncProfile(context.Background(), store.Users["usr_named"], DiscordIdentity{ID: "222", Username: "discordname"})
	if kept.DisplayName != "Chosen Name" {
		t.Fatalf("an Owner-chosen name was overwritten: %q", kept.DisplayName)
	}
}
