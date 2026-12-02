package memory

import (
	"context"
	"slices"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
)

func (s *Store) FindRolePermissions(_ context.Context, role model.Role) (model.RolePermissions, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.rolePermissions[role]
	if !ok {
		return model.RolePermissions{}, apperror.ErrNotFound
	}
	item.Permissions = slices.Clone(item.Permissions)
	return item, nil
}

func (s *Store) SaveRolePermissionsWithAudit(_ context.Context, item model.RolePermissions, revision int64, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rolePermissions[item.Role].Revision != revision {
		return apperror.ErrConflict
	}
	if s.rolePermissions == nil {
		s.rolePermissions = make(map[model.Role]model.RolePermissions)
	}
	item.Permissions = slices.Clone(item.Permissions)
	s.rolePermissions[item.Role] = item
	s.Audits = append(s.Audits, audit)
	return nil
}
