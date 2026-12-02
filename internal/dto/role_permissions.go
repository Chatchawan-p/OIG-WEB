package dto

type Permission struct {
	ID    string `json:"id" example:"members:read"`
	Label string `json:"label" example:"ดูรายชื่อสมาชิก"`
}

type PermissionState struct {
	Permission
	Enabled  bool `json:"enabled"`
	Editable bool `json:"editable"`
}

type RolePermissions struct {
	Role        string            `json:"role" enums:"Admin,Screener,Guest"`
	Revision    int64             `json:"revision" example:"0"`
	Permissions []PermissionState `json:"permissions"`
}

// UpdateRolePermissionsRequest either replaces the enabled set (permissions) or changes part of it
// (grant, revoke). The two forms cannot be mixed.
type UpdateRolePermissionsRequest struct {
	Revision    *int64   `json:"revision" binding:"required" example:"0"`
	Permissions []string `json:"permissions,omitempty" example:"members:read,penalties:read"`
	Grant       []string `json:"grant,omitempty" example:"announcements:write"`
	Revoke      []string `json:"revoke,omitempty" example:"members:delete"`
}
