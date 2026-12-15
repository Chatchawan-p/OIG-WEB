package handler

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/dto"
	appmiddleware "github.com/oig-police/oig-web/internal/http/middleware"
	"github.com/oig-police/oig-web/internal/http/response"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/platform/id"
	"github.com/oig-police/oig-web/internal/service"
)

const (
	oauthStateCookie    = "oig_oauth_state"
	returnToCookie      = "oig_return_to"
	discordCallbackPath = "/api/v1/auth/discord/callback"
)

type AuthHandler struct {
	service           *service.AuthService
	permissions       *service.AdminService
	policy            *authz.Policy
	allowedOrigins    []string
	secureCookies     bool
	passwordMinLength int
}

func NewAuthHandler(service *service.AuthService, allowedOrigins []string, secureCookies bool, passwordMinLength int, permissions *service.AdminService, policy *authz.Policy) *AuthHandler {
	return &AuthHandler{service: service, permissions: permissions, policy: policy, allowedOrigins: allowedOrigins, secureCookies: secureCookies, passwordMinLength: passwordMinLength}
}

// DiscordLogin godoc
// @Summary Start Discord OAuth2 login
// @Description Initiates Discord OAuth2 authentication. Sets a short-lived state cookie and redirects (HTTP 302) to Discord. Optional return_to must use an allowed frontend origin.
// @Tags Authentication
// @Param return_to query string false "Optional frontend destination URL (e.g. http://localhost:3000). Must match an allowed frontend origin. Do NOT use DISCORD_REDIRECT_URI here." example(http://localhost:3000)
// @Success 302
// @Failure 400 {object} response.Envelope
// @Router /api/v1/auth/discord/login [get]
func (h *AuthHandler) DiscordLogin(c *gin.Context) {
	state, err := id.New("state")
	if err != nil {
		response.FromError(c, err)
		return
	}
	if returnTo := strings.TrimSpace(c.Query("return_to")); returnTo != "" {
		value := allowedReturnURL(returnTo, h.allowedOrigins)
		if value == nil {
			response.FromError(c, validationError("return_to", "must use an allowed frontend origin"))
			return
		}
		h.setCookie(c, returnToCookie, value.String(), 300, discordCallbackPath)
	}
	h.setCookie(c, oauthStateCookie, state, 300, discordCallbackPath)
	c.Redirect(http.StatusFound, h.service.AuthorizationURL(state))
}

// DiscordCallback godoc
// @Summary Complete Discord OAuth2 login
// @Description Validates OAuth state and resolves the Discord user. With an allowed return_to, successful logins and unregistered accounts redirect to the frontend. Other results return JSON.
// @Tags Authentication
// @Produce json
// @Param code query string true "Discord authorization code"
// @Param state query string true "OAuth state"
// @Success 200 {object} response.Envelope{data=dto.AuthToken}
// @Success 303 "Redirect to the allowed frontend"
// @Failure 400 {object} response.Envelope
// @Failure 401 {object} response.Envelope
// @Failure 403 {object} response.Envelope
// @Router /api/v1/auth/discord/callback [get]
func (h *AuthHandler) DiscordCallback(c *gin.Context) {
	expectedState, err := c.Cookie(oauthStateCookie)
	if err != nil || expectedState == "" || c.Query("state") == "" || expectedState != c.Query("state") {
		// A browser coming back from Discord with a stale or missing state cookie (page reloaded, more than five
		// minutes at Discord, cookies blocked) is sent to the sign-in page with a message. A request that carries
		// neither code nor state is not part of a login and keeps the plain 401.
		if c.Query("code") != "" || c.Query("state") != "" {
			if frontend := h.loginReturnURL(c); frontend != nil {
				h.clearLoginCookies(c)
				h.redirectLoginError(c, frontend, "session_expired")
				return
			}
		}
		response.FromError(c, apperror.ErrUnauthorized)
		return
	}
	h.clearCookie(c, oauthStateCookie, discordCallbackPath)
	returnTo, cookieErr := c.Cookie(returnToCookie)
	if cookieErr == nil {
		h.clearCookie(c, returnToCookie, discordCallbackPath)
	}
	frontend := allowedReturnURL(returnTo, h.allowedOrigins)
	if c.Query("code") == "" && c.Query("error") != "" && frontend != nil {
		// The person pressed Cancel (or Discord refused) on the authorization page.
		h.redirectLoginError(c, frontend, "discord_cancelled")
		return
	}
	result, err := h.service.Callback(c.Request.Context(), c.Query("code"))
	if err != nil {
		if frontend != nil && errors.Is(err, apperror.ErrForbidden) {
			h.redirectLoginError(c, frontend, "account_not_registered")
			return
		}
		if errors.Is(err, apperror.ErrRateLimited) {
			_ = c.Error(err)
			if frontend != nil {
				h.redirectLoginError(c, frontend, "discord_rate_limited")
				return
			}
		}
		if errors.Is(err, apperror.ErrUnauthorized) {
			// Discord refused the code or the identity request. The client only sees a generic message, so the
			// reason (for example invalid_client after a secret change) goes to the request log.
			_ = c.Error(err)
			if frontend != nil {
				h.redirectLoginError(c, frontend, "discord_failed")
				return
			}
		}
		response.FromError(c, err)
		return
	}
	if frontend != nil {
		h.setAccessCookie(c, result)
		c.Redirect(http.StatusSeeOther, frontend.String())
		return
	}
	user, err := h.authUser(c, result.User)
	if err != nil {
		response.FromError(c, err)
		return
	}
	h.setAccessCookie(c, result)
	response.Success(c, http.StatusOK, "login completed successfully", dto.AuthToken{AccessToken: result.AccessToken, TokenType: "Bearer", ExpiresIn: result.ExpiresIn, User: user})
}

// Me godoc
// @Summary Get current user
// @Tags Authentication
// @Security BearerAuth
// @Produce json
// @Success 200 {object} response.Envelope{data=dto.AuthUser}
// @Failure 401 {object} response.Envelope
// @Router /api/v1/auth/me [get]
func (h *AuthHandler) Me(c *gin.Context) {
	user, err := h.authUser(c, appmiddleware.MustActor(c))
	if err != nil {
		response.FromError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, http.StatusOK, "get current user successfully", user)
}

func (h *AuthHandler) authUser(c *gin.Context, actor model.User) (dto.AuthUser, error) {
	ctx, err := h.permissions.WithPermissionSnapshot(c.Request.Context(), actor.Role)
	if err != nil {
		return dto.AuthUser{}, err
	}
	user := dto.AuthUserFromModel(actor, h.passwordMinLength)
	grants := h.policy.AllowedPermissions(ctx, actor.Role)
	user.Permissions = make([]dto.Permission, 0, len(grants))
	for _, grant := range grants {
		user.Permissions = append(user.Permissions, dto.Permission{ID: string(grant.Action), Label: grant.Label})
	}
	return user, nil
}

func (h *AuthHandler) completeSession(c *gin.Context, result service.AuthResult, message string) {
	user, err := h.authUser(c, result.User)
	if err != nil {
		response.FromError(c, err)
		return
	}
	h.setAccessCookie(c, result)
	response.Success(c, http.StatusOK, message, user)
}

// Logout godoc
// @Summary Revoke current user's active tokens
// @Tags Authentication
// @Security BearerAuth
// @Produce json
// @Success 200 {object} response.Envelope
// @Failure 401 {object} response.Envelope
// @Router /api/v1/auth/logout [post]
func (h *AuthHandler) Logout(c *gin.Context) {
	actor := appmiddleware.MustActor(c)
	if err := h.service.Logout(c.Request.Context(), actor); err != nil {
		response.FromError(c, err)
		return
	}
	h.clearCookie(c, appmiddleware.AccessCookieName, "/api/v1")
	response.Success(c, http.StatusOK, "logout completed successfully", nil)
}

// loginReturnURL is where a failed browser login goes back to: the destination remembered when the login started or,
// when that cookie is gone, the one allowed frontend origin that is served from the host being requested (or the
// only allowed origin). It is nil when neither identifies the frontend.
func (h *AuthHandler) loginReturnURL(c *gin.Context) *url.URL {
	if returnTo, err := c.Cookie(returnToCookie); err == nil {
		if destination := allowedReturnURL(returnTo, h.allowedOrigins); destination != nil {
			return destination
		}
	}
	var sameHost, all []*url.URL
	for _, origin := range h.allowedOrigins {
		destination, err := url.Parse(origin + "/")
		if err != nil || !destination.IsAbs() {
			continue
		}
		all = append(all, destination)
		if destination.Host == c.Request.Host {
			sameHost = append(sameHost, destination)
		}
	}
	if len(sameHost) == 1 {
		return sameHost[0]
	}
	if len(all) == 1 {
		return all[0]
	}
	return nil
}

func (h *AuthHandler) clearLoginCookies(c *gin.Context) {
	h.clearCookie(c, oauthStateCookie, discordCallbackPath)
	h.clearCookie(c, returnToCookie, discordCallbackPath)
}

// redirectLoginError sends the browser back to the frontend; the page shows the message for the error code.
func (h *AuthHandler) redirectLoginError(c *gin.Context, frontend *url.URL, code string) {
	destination := *frontend
	query := destination.Query()
	query.Set("discord_login_error", code)
	destination.RawQuery = query.Encode()
	c.Redirect(http.StatusSeeOther, destination.String())
}

func (h *AuthHandler) setCookie(c *gin.Context, name, value string, maxAge int, path string) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(name, value, maxAge, path, "", h.secureCookies, true)
}

func (h *AuthHandler) setAccessCookie(c *gin.Context, result service.AuthResult) {
	h.setCookie(c, appmiddleware.AccessCookieName, result.AccessToken, int(result.ExpiresIn), "/api/v1")
}

func (h *AuthHandler) clearCookie(c *gin.Context, name, path string) {
	h.setCookie(c, name, "", -1, path)
}
