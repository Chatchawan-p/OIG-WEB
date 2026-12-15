package handler

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/dto"
	appmiddleware "github.com/oig-police/oig-web/internal/http/middleware"
	"github.com/oig-police/oig-web/internal/http/response"
	"github.com/oig-police/oig-web/internal/service"
)

const passwordBodyLimit = 8 * 1024

type PasswordHandler struct {
	service *service.PasswordService
	auth    *AuthHandler
}

func NewPasswordHandler(passwords *service.PasswordService, auth *AuthHandler) *PasswordHandler {
	return &PasswordHandler{service: passwords, auth: auth}
}

func (h *PasswordHandler) RequireOrigin(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	origin := c.GetHeader("Origin")
	if !slices.Contains(h.auth.allowedOrigins, origin) || !passwordOrigin(origin) {
		response.FromError(c, apperror.ErrForbidden)
		c.Abort()
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, passwordBodyLimit)
	c.Next()
}

func passwordOrigin(origin string) bool {
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return parsed.Scheme == "https" || (parsed.Scheme == "http" &&
		(parsed.Hostname() == "localhost" || parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "::1"))
}

// Login godoc
// @Summary Sign in with Police ID and password
// @Description Uses the password set by the account holder and sets the OIG session cookie. Unknown accounts and incorrect passwords return the same error.
// @Tags Authentication
// @Accept json
// @Produce json
// @Param Origin header string true "Allowed frontend origin"
// @Param body body dto.PasswordLoginRequest true "Police ID and password"
// @Success 200 {object} response.Envelope{data=dto.AuthUser}
// @Failure 400,401,403,429 {object} response.Envelope
// @Router /api/v1/auth/password/login [post]
func (h *PasswordHandler) Login(c *gin.Context) {
	var request dto.PasswordLoginRequest
	if c.ShouldBindJSON(&request) != nil {
		response.FromError(c, validationError("credentials", "policeId and password are required"))
		return
	}
	result, err := h.service.Login(c.Request.Context(), request.PoliceID, request.Password, c.ClientIP())
	if err != nil {
		response.FromError(c, err)
		return
	}
	h.auth.completeSession(c, result, "password login completed")
}

// Set godoc
// @Summary Set or change the signed-in user's login password
// @Description Requires a linked Police ID. An existing password must be supplied to change it. Changing a password revokes other sessions and refreshes the current cookie.
// @Tags Authentication
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param Origin header string true "Allowed frontend origin"
// @Param body body dto.SetPasswordRequest true "New password and current password when applicable"
// @Success 200 {object} response.Envelope{data=dto.AuthUser}
// @Failure 400,401,403,409,429 {object} response.Envelope
// @Router /api/v1/auth/password [patch]
func (h *PasswordHandler) Set(c *gin.Context) {
	var request dto.SetPasswordRequest
	if c.ShouldBindJSON(&request) != nil {
		response.FromError(c, validationError("password", "is required"))
		return
	}
	result, err := h.service.Set(c.Request.Context(), appmiddleware.MustActor(c), request.CurrentPassword, request.Password, c.ClientIP())
	if err != nil {
		response.FromError(c, err)
		return
	}
	h.auth.completeSession(c, result, "password saved")
}

// IssueTemporary godoc
// @Summary Issue a temporary password for a user
// @Description Owner only. Replaces the user's password with a random one that works for 7 days and ends the account's open sessions. The password is returned once and is never stored in readable form. The user signs in with Police ID and this password, then chooses their own password. The account needs a linked Police ID, must not be a Guest or an Owner, and cannot be the caller's own.
// @Tags Authentication
// @Security BearerAuth
// @Produce json
// @Param id path string true "Stable user ID"
// @Param Origin header string true "Allowed frontend origin"
// @Success 200 {object} response.Envelope{data=dto.TemporaryPassword}
// @Failure 400,401,403,404,409 {object} response.Envelope
// @Router /api/v1/users/{id}/temporary-password [post]
func (h *PasswordHandler) IssueTemporary(c *gin.Context) {
	issued, err := h.service.IssueTemporary(c.Request.Context(), appmiddleware.MustActor(c), c.Param("id"))
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "temporary password issued", dto.TemporaryPassword{Password: issued.Password, ExpiresAt: issued.ExpiresAt})
}

// RemovePasskey godoc
// @Summary Delete the signed-in user's own Passkey
// @Description Lets the account holder remove their Passkey and register a new one. An account with a password must supply it as currentPassword. Other sessions of the account end and the current cookie is refreshed. 404 when there is no Passkey.
// @Tags Authentication
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param Origin header string true "Allowed frontend origin"
// @Param body body dto.RemovePasskeyRequest false "Current password when the account has one"
// @Success 200 {object} response.Envelope{data=dto.AuthUser}
// @Failure 400,401,403,404,409,429 {object} response.Envelope
// @Router /api/v1/auth/passkey/remove [post]
func (h *PasswordHandler) RemovePasskey(c *gin.Context) {
	var request dto.RemovePasskeyRequest
	if err := c.ShouldBindJSON(&request); err != nil && !errors.Is(err, io.EOF) {
		response.FromError(c, validationError("currentPassword", "must be a string"))
		return
	}
	result, err := h.service.RemovePasskey(c.Request.Context(), appmiddleware.MustActor(c), request.CurrentPassword, c.ClientIP())
	if err != nil {
		response.FromError(c, err)
		return
	}
	h.auth.completeSession(c, result, "passkey removed")
}
