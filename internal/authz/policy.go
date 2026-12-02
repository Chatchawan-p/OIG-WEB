// Package authz provides the centralized OIG role policy.
package authz

import (
	"context"

	"github.com/oig-police/oig-web/internal/model"
)

type Action string

const (
	ReadMembers       Action = "members:read"
	WriteMembers      Action = "members:write"
	ReadPenalties     Action = "penalties:read"
	WritePenalties    Action = "penalties:write"
	ReadPenaltyTypes  Action = "penalty_types:read"
	WritePenaltyTypes Action = "penalty_types:write"
	ReadCatalog       Action = "catalog:read"
	WriteCatalog      Action = "catalog:write"
	ReadUsers         Action = "users:read"
	WriteUserRoles    Action = "users:roles:write"
	ReadAudit         Action = "audit:read"
	ReadMetadata      Action = "metadata:read"
	ReadEvidence      Action = "evidence:read"

	// PardonPenalties and DeleteMembers default to Owner/Admin, matching the
	// legacy UI, which only rendered those controls for those two roles.
	PardonPenalties Action = "penalties:pardon"
	DeleteMembers   Action = "members:delete"
	// By default, operational roles can read announcements and only Owner can write.
	ReadAnnouncements  Action = "announcements:read"
	WriteAnnouncements Action = "announcements:write"
)

type Policy struct {
	permissions map[model.Role]map[Action]struct{}
}

type Permission struct {
	Action Action
	Label  string
}

var permissionCatalog = []Permission{
	{ReadMembers, "ดูรายชื่อสมาชิก"}, {WriteMembers, "เพิ่มและแก้ไขสมาชิก"}, {DeleteMembers, "ลบสมาชิก"},
	{ReadPenalties, "ดูประวัติการลงโทษ"}, {WritePenalties, "บันทึกการลงโทษ"}, {PardonPenalties, "อภัยโทษ"},
	{ReadPenaltyTypes, "ดูประเภทโทษ"}, {WritePenaltyTypes, "จัดการประเภทโทษ"}, {ReadCatalog, "ดูตารางบทลงโทษ"},
	{WriteCatalog, "จัดการตารางบทลงโทษ"}, {ReadEvidence, "ดูภาพหลักฐาน"}, {ReadMetadata, "ดูข้อมูลสังกัด"},
	{ReadAnnouncements, "อ่านประกาศ"}, {WriteAnnouncements, "จัดการประกาศ"},
	{ReadUsers, "ดูรายชื่อผู้ใช้งาน"}, {WriteUserRoles, "เพิ่มผู้ใช้และปรับยศตามลำดับสิทธิ์"}, {ReadAudit, "ดูประวัติการทำงาน"},
}

func Permissions() []Permission { return append([]Permission(nil), permissionCatalog...) }

// ConfigurableRole reports whether Owner may adjust the grants of a role.
// Owner always keeps every grant so the settings can never be locked out.
func ConfigurableRole(role model.Role) bool {
	return role == model.RoleAdmin || role == model.RoleScreener || role == model.RoleGuest
}

// Editable reports whether a single grant can be toggled for the role. Granting
// users:roles:write never bypasses the role hierarchy enforced by CanChangeRole.
func Editable(role model.Role, action Action) bool {
	return ConfigurableRole(role)
}

type permissionSnapshot struct {
	role    model.Role
	enabled map[Action]bool
}

type permissionContextKey struct{}

func WithRolePermissions(ctx context.Context, settings model.RolePermissions) context.Context {
	enabled := make(map[Action]bool, len(settings.Permissions))
	for _, permission := range settings.Permissions {
		enabled[Action(permission)] = true
	}
	return context.WithValue(ctx, permissionContextKey{}, permissionSnapshot{role: settings.Role, enabled: enabled})
}

func HasRoleSnapshot(ctx context.Context, role model.Role) bool {
	snapshot, ok := ctx.Value(permissionContextKey{}).(permissionSnapshot)
	return ok && snapshot.role == role
}

func (p *Policy) AllowedPermissions(ctx context.Context, role model.Role) []Permission {
	items := make([]Permission, 0, len(permissionCatalog))
	for _, entry := range permissionCatalog {
		if p.Allows(ctx, role, entry.Action) {
			items = append(items, entry)
		}
	}
	return items
}

func (p *Policy) Allows(ctx context.Context, role model.Role, action Action) bool {
	if snapshot, ok := ctx.Value(permissionContextKey{}).(permissionSnapshot); ok && snapshot.role == role && Editable(role, action) {
		return snapshot.enabled[action]
	}
	return p.Can(role, action)
}

func New() *Policy {
	allOperational := []Action{ReadMembers, WriteMembers, ReadPenalties, WritePenalties, ReadPenaltyTypes, ReadCatalog, ReadUsers, ReadAudit, ReadMetadata, ReadEvidence, ReadAnnouncements}
	permissions := map[model.Role]map[Action]struct{}{
		model.RoleOwner:    {},
		model.RoleScreener: {},
		model.RoleAdmin:    {},
		model.RoleGuest:    {},
	}
	for _, action := range allOperational {
		permissions[model.RoleOwner][action] = struct{}{}
		permissions[model.RoleScreener][action] = struct{}{}
		permissions[model.RoleAdmin][action] = struct{}{}
	}
	for _, action := range []Action{WritePenaltyTypes, WriteCatalog, WriteUserRoles, PardonPenalties, DeleteMembers, WriteAnnouncements} {
		permissions[model.RoleOwner][action] = struct{}{}
	}
	for _, action := range []Action{WritePenaltyTypes, WriteCatalog, PardonPenalties, DeleteMembers, WriteUserRoles} {
		permissions[model.RoleAdmin][action] = struct{}{}
	}
	return &Policy{permissions: permissions}
}

func (p *Policy) Can(role model.Role, action Action) bool {
	actions, ok := p.permissions[role]
	if !ok {
		return false
	}
	_, ok = actions[action]
	return ok
}

// CanChangeRole applies the stricter hierarchy used for role mutations.
// Owner is provisioned out of band and cannot be assigned through the API.
func (p *Policy) CanChangeRole(actor, target model.User, next model.Role) bool {
	if actor.UserID == target.UserID || next == model.RoleOwner || target.Role == model.RoleOwner {
		return false
	}
	switch actor.Role {
	case model.RoleOwner:
		return next == model.RoleScreener || next == model.RoleAdmin || next == model.RoleGuest
	case model.RoleAdmin:
		return target.Role != model.RoleScreener && (next == model.RoleAdmin || next == model.RoleGuest)
	default:
		return false
	}
}
