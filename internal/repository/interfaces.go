// Package repository defines persistence boundaries used by services.
package repository

import (
	"context"
	"time"

	"github.com/oig-police/oig-web/internal/model"
)

type Page struct {
	Number int
	Limit  int
}

type MemberFilter struct {
	Query            string
	EmploymentStatus string
	Discipline       string
	Department       string
	Unit             string
	GenerationMin    *int
	GenerationMax    *int
	Page             Page
}

type AuditFilter struct{ Page Page }

type RolePermissionRepository interface {
	FindRolePermissions(context.Context, model.Role) (model.RolePermissions, error)
	SaveRolePermissionsWithAudit(context.Context, model.RolePermissions, int64, model.AuditLog) error
}

type PasskeyRepository interface {
	FindUserByID(context.Context, string) (model.User, error)
	FindUserByPoliceID(context.Context, string) (model.User, error)
	SetUserPoliceID(context.Context, model.User, string, model.AuditLog) error
	SavePasskey(context.Context, model.User, string, []byte, model.AuditLog) error
	RecordPasskeyLogin(context.Context, model.User, []byte, string, time.Time, model.AuditLog) error
	RemovePasskey(context.Context, model.User, model.AuditLog) error
}

type PasswordRepository interface {
	FindUserByID(context.Context, string) (model.User, error)
	FindUserByPoliceID(context.Context, string) (model.User, error)
	SavePassword(context.Context, model.User, []byte, model.AuditLog) error
	// RemovePasskey deletes the account's Passkey so a new one can be registered, and ends its open sessions.
	// It returns apperror.ErrConflict when the account changed since it was read.
	RemovePasskey(context.Context, model.User, model.AuditLog) error
	// SaveTemporaryPassword replaces the account's password with one that stops working at expiresAt and ends its
	// open sessions. It returns apperror.ErrConflict when the account changed since it was read.
	SaveTemporaryPassword(ctx context.Context, target model.User, hash []byte, expiresAt time.Time, audit model.AuditLog) error
	UsePasswordAttempt(context.Context, string, time.Time, int) (bool, error)
}

type UserRepository interface {
	FindUserByID(context.Context, string) (model.User, error)
	FindUserByDiscordID(context.Context, string) (model.User, error)
	ListUsers(context.Context, Page) ([]model.User, int64, error)
	UpdateUserRoleWithAudit(context.Context, string, model.Role, time.Time, model.AuditLog) (model.User, error)
	RenameUserWithAudit(context.Context, model.User, string, model.AuditLog) (model.User, error)
	UpdateUserDiscordIDWithAudit(context.Context, string, string, time.Time, model.AuditLog) (model.User, error)
	IncrementTokenVersion(context.Context, string, time.Time) error
	UpdateUserProfile(ctx context.Context, user model.User, displayName, avatarURL string, now time.Time) error
	CreateUserWithAudit(context.Context, model.User, model.AuditLog) error
	CountUsersByRoles(context.Context, ...model.Role) (int64, error)
	DeactivateUserWithAudit(context.Context, model.User, time.Time, model.AuditLog) error
	ReactivateUserWithAudit(context.Context, string, UserReactivation, time.Time, model.AuditLog) (model.User, error)
}

// UserReactivation is what changes when a closed account is opened again. Empty DisplayName keeps the stored
// name; empty PoliceID leaves the account unlinked.
type UserReactivation struct {
	Role               model.Role
	DisplayName        string
	DisplayNameManaged bool
	PoliceID           string
}

type MemberRepository interface {
	ListMembers(context.Context, MemberFilter) ([]model.PoliceMember, int64, error)
	FindMemberByID(context.Context, string) (model.PoliceMember, error)
	FindMemberByPoliceID(context.Context, string) (model.PoliceMember, error)
	CreateMemberWithAudit(context.Context, model.PoliceMember, model.AuditLog) error
	BulkCreateMembersWithAudit(context.Context, []model.PoliceMember, []model.AuditLog) error
	UpdateMemberWithHistoryAndAudit(context.Context, model.PoliceMember, *model.NameHistory, model.AuditLog) error
	// UpdateMemberStatusWithAudit is a manual status change: it also drops any automatic-restore marker.
	UpdateMemberStatusWithAudit(context.Context, string, string, time.Time, model.AuditLog) (model.PoliceMember, error)
	SoftDeleteMemberWithAudit(context.Context, string, time.Time, model.AuditLog) error
	ListNameHistory(context.Context, string) ([]model.NameHistory, error)
}

type PenaltyRepository interface {
	ListPenaltyTypes(context.Context) ([]model.PenaltyType, error)
	FindPenaltyTypesByIdentifiers(context.Context, []string) ([]model.PenaltyType, error)
	CreatePenaltyTypeWithAudit(context.Context, model.PenaltyType, model.AuditLog) error
	DeletePenaltyTypeWithAudit(context.Context, string, model.AuditLog) error
	UpdatePenaltyTypeBehaviorWithAudit(ctx context.Context, typeID string, behavior model.PenaltyBehavior, audit model.AuditLog) (model.PenaltyType, error)
	CreatePenaltyWithAudit(context.Context, model.Penalty, model.AuditLog, time.Time) (int, error)
	FindPenaltyByID(context.Context, string) (model.Penalty, error)
	FindPenaltyByEvidenceID(context.Context, string) (model.Penalty, error)
	ListMemberPenalties(context.Context, string) ([]model.Penalty, error)
	PardonPenaltyWithAudit(context.Context, string, string, string, time.Time, model.AuditLog) (model.Penalty, int, error)
	SuspensionRepository
	RecalculateMemberPenaltyCount(context.Context, string, time.Time) (int, error)
	RecalculateAllPenaltyCounts(context.Context, time.Time) error
}

// SuspensionRepository keeps member status in step with the period of suspension penalties.
type SuspensionRepository interface {
	// SuspendMemberWithAudit moves a member from status `from` to พักราชการ and remembers `from`.
	// It returns apperror.ErrConflict when the member is no longer in `from`.
	SuspendMemberWithAudit(ctx context.Context, memberID, from string, now time.Time, audit model.AuditLog) error
	// RestoreMemberWithAudit returns a penalty-suspended member to `to`. It returns apperror.ErrConflict when the
	// member is no longer suspended from `to` (restored by someone else, or changed by hand).
	RestoreMemberWithAudit(ctx context.Context, memberID, to string, now time.Time, audit model.AuditLog) error
	// ListPenaltySuspendedMembers returns members whose suspension a penalty is holding.
	ListPenaltySuspendedMembers(context.Context) ([]model.PoliceMember, error)
	// ListDueSuspensions returns unpardoned, pending suspension penalties whose start has arrived.
	ListDueSuspensions(context.Context, time.Time) ([]model.Penalty, error)
	ClearSuspensionPending(ctx context.Context, penaltyID string) error
}

type CatalogRepository interface {
	ListPenaltyRules(context.Context) ([]model.PenaltyRule, error)
	CreatePenaltyRuleWithAudit(context.Context, model.PenaltyRule, model.AuditLog) error
	UpdatePenaltyRuleWithAudit(context.Context, model.PenaltyRule, model.AuditLog) (model.PenaltyRule, error)
	DeletePenaltyRuleWithAudit(context.Context, string, model.AuditLog) error
}

type AuditRepository interface {
	ListAuditLogs(context.Context, AuditFilter) ([]model.AuditLog, int64, error)
}

type AnnouncementRepository interface {
	ListAnnouncements(context.Context, Page) ([]model.Announcement, int64, error)
	CreateAnnouncementWithAudit(context.Context, model.Announcement, model.AuditLog) error
	// DeleteAnnouncementWithAudit returns the removed announcement so its stored images can be cleaned up.
	DeleteAnnouncementWithAudit(context.Context, string, model.AuditLog) (model.Announcement, error)
	FindAnnouncementByImageID(context.Context, string) (model.Announcement, error)
}

type OptionRepository interface {
	FindOptionList(context.Context, string) (model.OptionList, error)
	SaveOptionListWithAudit(context.Context, model.OptionList, int64, model.AuditLog) error
}

type MetadataRepository interface {
	ListDepartments(context.Context) ([]string, error)
}

type Store interface {
	RolePermissionRepository
	OptionRepository
	UserRepository
	MemberRepository
	PenaltyRepository
	CatalogRepository
	AuditRepository
	MetadataRepository
	AnnouncementRepository
}
