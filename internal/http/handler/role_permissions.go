package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/oig-police/oig-web/internal/dto"
	appmiddleware "github.com/oig-police/oig-web/internal/http/middleware"
	"github.com/oig-police/oig-web/internal/http/response"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/service"
)

// ListRolePermissions godoc
// @Summary List permissions by system role
// @Description Owner and Screener can view current grants for Admin, Screener, and Guest. Revision zero uses the original defaults.
// @Tags Administration
// @Security BearerAuth
// @Produce json
// @Success 200 {object} response.Envelope{data=[]dto.RolePermissions}
// @Failure 401,403 {object} response.Envelope
// @Router /api/v1/role-permissions [get]
func (h *AdminHandler) ListRolePermissions(c *gin.Context) {
	items, err := h.service.ListRolePermissions(c.Request.Context(), appmiddleware.MustActor(c))
	if err != nil {
		response.FromError(c, err)
		return
	}
	views := make([]dto.RolePermissions, 0, len(items))
	for _, item := range items {
		views = append(views, rolePermissionsDTO(item))
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, http.StatusOK, "get role permissions successfully", views)
}

// UpdateRolePermissions godoc
// @Summary Change the editable permissions for Admin or Screener
// @Description Owner only. Send the current revision and either the full list of enabled permission IDs (`permissions`) or only the changes: `grant` (IDs to turn on) and `revoke` (IDs to turn off). The two forms cannot be mixed. A stale revision returns 409.
// @Tags Administration
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param role path string true "System role" Enums(Admin,Screener)
// @Param body body dto.UpdateRolePermissionsRequest true "Current revision plus either the full set or the grant/revoke changes"
// @Success 200 {object} response.Envelope{data=dto.RolePermissions}
// @Failure 400,401,403,409 {object} response.Envelope
// @Router /api/v1/role-permissions/{role} [patch]
func (h *AdminHandler) UpdateRolePermissions(c *gin.Context) {
	var body dto.UpdateRolePermissionsRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if c.ShouldBindJSON(&body) != nil {
		response.FromError(c, validationError("body", "revision and either permissions or changes are required"))
		return
	}
	partial := len(body.Grant) > 0 || len(body.Revoke) > 0
	switch {
	case body.Permissions != nil && partial:
		response.FromError(c, validationError("permissions", "cannot be combined with grant or revoke"))
		return
	case body.Permissions == nil && !partial:
		response.FromError(c, validationError("body", "send permissions, or at least one of grant or revoke"))
		return
	}
	actor, role := appmiddleware.MustActor(c), model.Role(c.Param("role"))
	var (
		item service.RolePermissionView
		err  error
	)
	if partial {
		item, err = h.service.PatchRolePermissions(c.Request.Context(), actor, role, body.Grant, body.Revoke, *body.Revision)
	} else {
		item, err = h.service.UpdateRolePermissions(c.Request.Context(), actor, role, body.Permissions, *body.Revision)
	}
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "role permissions saved", rolePermissionsDTO(item))
}

func rolePermissionsDTO(item service.RolePermissionView) dto.RolePermissions {
	view := dto.RolePermissions{Role: string(item.Role), Revision: item.Revision, Permissions: make([]dto.PermissionState, 0, len(item.Permissions))}
	for _, grant := range item.Permissions {
		view.Permissions = append(view.Permissions, dto.PermissionState{
			Permission: dto.Permission{ID: string(grant.Action), Label: grant.Label},
			Enabled:    grant.Enabled,
			Editable:   grant.Editable,
		})
	}
	return view
}
