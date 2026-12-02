package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/model"
)

type RolePermissionView struct {
	Role        model.Role
	Revision    int64
	Permissions []PermissionState
}

type PermissionState struct {
	authz.Permission
	Enabled  bool
	Editable bool
}

func (s *AdminService) loadRolePermissions(ctx context.Context, role model.Role) (model.RolePermissions, error) {
	item := model.RolePermissions{Role: role}
	if !authz.ConfigurableRole(role) {
		return item, nil
	}
	saved, err := s.permissions.FindRolePermissions(ctx, role)
	if !errors.Is(err, apperror.ErrNotFound) {
		return saved, err
	}
	for _, entry := range authz.Permissions() {
		if authz.Editable(role, entry.Action) && s.policy.Can(role, entry.Action) {
			item.Permissions = append(item.Permissions, string(entry.Action))
		}
	}
	return item, nil
}

func (s *AdminService) WithPermissionSnapshot(ctx context.Context, role model.Role) (context.Context, error) {
	if !authz.ConfigurableRole(role) || authz.HasRoleSnapshot(ctx, role) {
		return ctx, nil
	}
	item, err := s.loadRolePermissions(ctx, role)
	if err != nil {
		return ctx, err
	}
	return authz.WithRolePermissions(ctx, item), nil
}

func (s *AdminService) permissionView(ctx context.Context, item model.RolePermissions) RolePermissionView {
	ctx = authz.WithRolePermissions(ctx, item)
	view := RolePermissionView{Role: item.Role, Revision: item.Revision}
	for _, entry := range authz.Permissions() {
		view.Permissions = append(view.Permissions, PermissionState{
			Permission: entry,
			Enabled:    s.policy.Allows(ctx, item.Role, entry.Action),
			Editable:   authz.Editable(item.Role, entry.Action),
		})
	}
	return view
}

func (s *AdminService) ListRolePermissions(ctx context.Context, actor model.User) ([]RolePermissionView, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.WriteUserRoles) {
		return nil, apperror.ErrForbidden
	}
	views := make([]RolePermissionView, 0, 3)
	for _, role := range []model.Role{model.RoleAdmin, model.RoleScreener, model.RoleGuest} {
		item, err := s.loadRolePermissions(ctx, role)
		if err != nil {
			return nil, err
		}
		views = append(views, s.permissionView(ctx, item))
	}
	return views, nil
}

func (s *AdminService) UpdateRolePermissions(ctx context.Context, actor model.User, role model.Role, grants []string, revision int64) (RolePermissionView, error) {
	if actor.Role != model.RoleOwner || !authz.ConfigurableRole(role) {
		return RolePermissionView{}, apperror.ErrForbidden
	}
	if grants == nil || revision < 0 {
		return RolePermissionView{}, apperror.ErrInvalid
	}
	selected := make(map[string]bool, len(grants))
	for _, grant := range grants {
		selected[grant] = true
	}
	item := model.RolePermissions{Role: role, Revision: revision + 1, Permissions: make([]string, 0, len(grants)), UpdatedAt: s.now().UTC()}
	for _, entry := range authz.Permissions() {
		action := string(entry.Action)
		if authz.Editable(role, entry.Action) && selected[action] {
			item.Permissions = append(item.Permissions, action)
		}
	}
	if len(item.Permissions) != len(grants) {
		return RolePermissionView{}, &apperror.ValidationError{Details: []apperror.FieldError{{Field: "permissions", Message: "must contain unique, editable permission IDs for this role"}}}
	}

	previous, err := s.loadRolePermissions(ctx, role)
	if err != nil {
		return RolePermissionView{}, err
	}
	if previous.Revision != revision {
		return RolePermissionView{}, apperror.ErrConflict
	}
	before := s.permissionView(ctx, previous)
	after := s.permissionView(ctx, item)
	var changes []string
	for i, grant := range after.Permissions {
		if grant.Enabled == before.Permissions[i].Enabled {
			continue
		}
		status := "ปิด"
		if grant.Enabled {
			status = "เปิด"
		}
		changes = append(changes, status+" "+grant.Label)
	}
	if len(changes) == 0 {
		return before, nil
	}
	audit, err := newAudit(actor, "role.permissions_changed", "role", string(role), fmt.Sprintf("ปรับสิทธิ์ %s (%s)", role, strings.Join(changes, ", ")), item.UpdatedAt)
	if err != nil {
		return RolePermissionView{}, err
	}
	if err := s.permissions.SaveRolePermissionsWithAudit(ctx, item, revision, audit); err != nil {
		return RolePermissionView{}, err
	}
	return after, nil
}

// PatchRolePermissions turns individual permissions on (grant) or off (revoke) without restating the rest.
func (s *AdminService) PatchRolePermissions(ctx context.Context, actor model.User, role model.Role, grant, revoke []string, revision int64) (RolePermissionView, error) {
	if actor.Role != model.RoleOwner || !authz.ConfigurableRole(role) {
		return RolePermissionView{}, apperror.ErrForbidden
	}
	if len(grant)+len(revoke) == 0 || revision < 0 {
		return RolePermissionView{}, apperror.ErrInvalid
	}
	previous, err := s.loadRolePermissions(ctx, role)
	if err != nil {
		return RolePermissionView{}, err
	}
	if previous.Revision != revision {
		return RolePermissionView{}, apperror.ErrConflict
	}
	known := map[string]bool{}
	enabled := map[string]bool{}
	for _, entry := range s.permissionView(ctx, previous).Permissions {
		if entry.Editable {
			known[string(entry.Action)] = true
			enabled[string(entry.Action)] = entry.Enabled
		}
	}
	validation := &apperror.ValidationError{}
	touched := map[string]bool{}
	apply := func(field string, ids []string, on bool) {
		for i, id := range ids {
			switch {
			case !known[id]:
				validation.Add(fmt.Sprintf("%s[%d]", field, i), "must be an editable permission ID for this role")
			case touched[id]:
				validation.Add(fmt.Sprintf("%s[%d]", field, i), "is listed more than once")
			default:
				touched[id] = true
				enabled[id] = on
			}
		}
	}
	apply("grant", grant, true)
	apply("revoke", revoke, false)
	if err := validation.OrNil(); err != nil {
		return RolePermissionView{}, err
	}
	result := make([]string, 0, len(enabled))
	for _, entry := range authz.Permissions() {
		if id := string(entry.Action); known[id] && enabled[id] {
			result = append(result, id)
		}
	}
	return s.UpdateRolePermissions(ctx, actor, role, result, revision)
}
