package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/dto"
	appmiddleware "github.com/oig-police/oig-web/internal/http/middleware"
	"github.com/oig-police/oig-web/internal/http/response"
	"github.com/oig-police/oig-web/internal/service"
)

const (
	passkeyCookie       = "oig_passkey_state"
	passkeyRegisterPath = "/api/v1/auth/passkey/register"
	passkeyLoginPath    = "/api/v1/auth/passkey/login"
	passkeyBodyLimit    = 64 * 1024
)

type PasskeyHandler struct {
	service *service.PasskeyService
	auth    *AuthHandler
}

func NewPasskeyHandler(s *service.PasskeyService, auth *AuthHandler) *PasskeyHandler {
	return &PasskeyHandler{service: s, auth: auth}
}

func (h *PasskeyHandler) RequireOrigin(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if c.GetHeader("Origin") != h.service.Origin() {
		response.FromError(c, apperror.ErrForbidden)
		c.Abort()
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, passkeyBodyLimit)
	c.Next()
}

// SetPoliceID godoc
// @Summary Link a Police ID to a user account
// @Description Owner only. An empty Police ID removes the link. Changing an existing link clears its password and passkey and revokes active tokens.
// @Tags Authentication
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param id path string true "Stable user ID"
// @Param Origin header string true "Configured frontend origin"
// @Param body body dto.PoliceIDRequest true "Police ID as a string, or an empty string to remove it"
// @Success 200 {object} response.Envelope
// @Failure 400,401,403,404,409 {object} response.Envelope
// @Router /api/v1/users/{id}/police-id [patch]
func (h *PasskeyHandler) SetPoliceID(c *gin.Context) {
	var request dto.PoliceIDRequest
	if c.ShouldBindJSON(&request) != nil || request.PoliceID == nil {
		response.FromError(c, validationError("policeId", "is required"))
		return
	}
	if err := h.service.SetPoliceID(c.Request.Context(), appmiddleware.MustActor(c), c.Param("id"), *request.PoliceID); err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Police ID saved", nil)
}

// ResetPasskey godoc
// @Summary Delete another user's Passkey
// @Description Owner only. Removes the user's Passkey so they can register a new one, keeping their Police ID and password, and ends the account's open sessions. Not for Owner accounts or the caller's own account. 404 when the user has no Passkey.
// @Tags Authentication
// @Security BearerAuth
// @Produce json
// @Param id path string true "Stable user ID"
// @Param Origin header string true "Configured frontend origin"
// @Success 200 {object} response.Envelope
// @Failure 401,403,404,409 {object} response.Envelope
// @Router /api/v1/users/{id}/passkey [delete]
func (h *PasskeyHandler) ResetPasskey(c *gin.Context) {
	if err := h.service.ResetPasskey(c.Request.Context(), appmiddleware.MustActor(c), c.Param("id")); err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Passkey removed", nil)
}

// BeginRegistration godoc
// @Summary Start passkey registration for the signed-in user
// @Description Requires a linked Police ID. Returns WebAuthn creation options and sets a short-lived state cookie.
// @Tags Authentication
// @Security BearerAuth
// @Produce json
// @Param Origin header string true "Configured frontend origin"
// @Success 200 {object} response.Envelope{data=dto.PasskeyOptions}
// @Failure 401,403,409 {object} response.Envelope
// @Router /api/v1/auth/passkey/register/begin [post]
func (h *PasskeyHandler) BeginRegistration(c *gin.Context) {
	options, state, err := h.service.BeginRegistration(appmiddleware.MustActor(c))
	if err != nil {
		response.FromError(c, err)
		return
	}
	h.auth.setCookie(c, passkeyCookie, state, int(service.PasskeyTimeout.Seconds()), passkeyRegisterPath)
	response.Success(c, http.StatusOK, "passkey registration started", options)
}

// FinishRegistration godoc
// @Summary Register the signed-in user's passkey
// @Description Requires the state cookie and the credential returned by WebAuthn create. The user must verify on the authenticator.
// @Tags Authentication
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param Origin header string true "Configured frontend origin"
// @Param credential body dto.PasskeyCredential true "WebAuthn registration credential JSON"
// @Success 200 {object} response.Envelope
// @Failure 400,401,403,409 {object} response.Envelope
// @Router /api/v1/auth/passkey/register/finish [post]
func (h *PasskeyHandler) FinishRegistration(c *gin.Context) {
	state, _ := c.Cookie(passkeyCookie)
	h.auth.clearCookie(c, passkeyCookie, passkeyRegisterPath)
	raw, err := c.GetRawData()
	if err != nil {
		response.FromError(c, apperror.ErrInvalid)
		return
	}
	if err := h.service.FinishRegistration(c.Request.Context(), appmiddleware.MustActor(c), state, raw); err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "passkey registered", nil)
}

// BeginLogin godoc
// @Summary Start Police ID and passkey login
// @Description Returns WebAuthn request options and sets a short-lived state cookie. Options do not disclose whether the Police ID has an account.
// @Tags Authentication
// @Accept json
// @Produce json
// @Param Origin header string true "Configured frontend origin"
// @Param body body dto.PoliceIDRequest true "Police ID"
// @Success 200 {object} response.Envelope{data=dto.PasskeyOptions}
// @Failure 400,403 {object} response.Envelope
// @Router /api/v1/auth/passkey/login/begin [post]
func (h *PasskeyHandler) BeginLogin(c *gin.Context) {
	var request dto.PoliceIDRequest
	if c.ShouldBindJSON(&request) != nil || request.PoliceID == nil {
		response.FromError(c, validationError("policeId", "is required"))
		return
	}
	options, state, err := h.service.BeginLogin(*request.PoliceID)
	if err != nil {
		response.FromError(c, err)
		return
	}
	h.auth.setCookie(c, passkeyCookie, state, int(service.PasskeyTimeout.Seconds()), passkeyLoginPath)
	response.Success(c, http.StatusOK, "passkey login started", options)
}

// FinishLogin godoc
// @Summary Verify a passkey and start an OIG session
// @Description Requires the state cookie and the assertion returned by WebAuthn get. Successful verification sets the normal OIG session cookie.
// @Tags Authentication
// @Accept json
// @Produce json
// @Param Origin header string true "Configured frontend origin"
// @Param credential body dto.PasskeyCredential true "WebAuthn assertion credential JSON"
// @Success 200 {object} response.Envelope{data=dto.AuthUser}
// @Failure 400,401,403 {object} response.Envelope
// @Router /api/v1/auth/passkey/login/finish [post]
func (h *PasskeyHandler) FinishLogin(c *gin.Context) {
	state, _ := c.Cookie(passkeyCookie)
	h.auth.clearCookie(c, passkeyCookie, passkeyLoginPath)
	raw, err := c.GetRawData()
	if err != nil {
		response.FromError(c, apperror.ErrInvalid)
		return
	}
	result, err := h.service.FinishLogin(c.Request.Context(), state, raw)
	if err != nil {
		_ = c.Error(err) // keeps the specific reason in the request log; the client gets a generic error
		response.FromError(c, err)
		return
	}
	h.auth.completeSession(c, result, "passkey login completed")
}
