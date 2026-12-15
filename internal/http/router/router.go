// Package router wires middleware and route handlers.
package router

import (
	"log/slog"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/config"
	"github.com/oig-police/oig-web/internal/http/handler"
	appmiddleware "github.com/oig-police/oig-web/internal/http/middleware"
	"github.com/oig-police/oig-web/internal/http/response"
	"github.com/oig-police/oig-web/internal/service"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

type Dependencies struct {
	Auth      *service.AuthService
	Passkey   *service.PasskeyService
	Password  *service.PasswordService
	Members   *service.MemberService
	Penalties *service.PenaltyService
	Admin     *service.AdminService
	Policy    *authz.Policy
}

// New constructs the HTTP router and optionally registers the business API.
func New(cfg config.Config, log *slog.Logger, checker handler.HealthChecker, dependencies ...Dependencies) *gin.Engine {
	if cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}
	engine := gin.New()
	_ = engine.SetTrustedProxies(nil)
	engine.Use(
		appmiddleware.RequestID(),
		appmiddleware.SecurityHeaders(),
		appmiddleware.CORS(cfg.CORSAllowedOrigins),
		appmiddleware.Logging(log),
		appmiddleware.Recovery(log),
	)

	health := handler.NewHealthHandler(checker)
	engine.GET("/health", health.Health)
	engine.GET("/ready", health.Ready)

	if len(dependencies) > 0 && dependencies[0].Auth != nil {
		registerAPI(engine, cfg, dependencies[0])
	}

	if cfg.SwaggerEnabled {
		engine.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	}

	engine.GET("/", func(c *gin.Context) {
		if _, err := os.Stat("index.html"); err == nil {
			revalidate(c)
			c.File("index.html")
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok", "app": "OIG Police Management API"})
	})

	// The user manual is static, contains no data, and is built by scripts/build-manual.mjs.
	engine.GET("/manual", serveStaticFile("manual/index.html"))
	engine.GET("/manual/OIG-user-manual.pdf", serveStaticFile("manual/OIG-user-manual.pdf"))

	// The privacy policy is public: Google requires a link to it on the OAuth consent screen.
	engine.GET("/privacy", serveStaticFile("privacy.html"))

	engine.NoRoute(func(c *gin.Context) {
		response.Failure(c, http.StatusNotFound, "route not found", "NOT_FOUND", nil)
	})
	return engine
}

func registerAPI(engine *gin.Engine, cfg config.Config, dependencies Dependencies) {
	passwordMinLength := service.DefaultPasswordMinLength
	if dependencies.Password != nil {
		passwordMinLength = dependencies.Password.MinLength()
	}
	authHandler := handler.NewAuthHandler(dependencies.Auth, cfg.CORSAllowedOrigins, cfg.AppEnv == "production" || cfg.AppEnv == "staging", passwordMinLength, dependencies.Admin, dependencies.Policy)
	memberHandler := handler.NewMemberHandler(dependencies.Members)
	penaltyHandler := handler.NewPenaltyHandler(dependencies.Penalties, cfg.EvidenceMaxBytes, service.UTCNow, dependencies.Policy)
	adminHandler := handler.NewAdminHandler(dependencies.Admin, cfg.EvidenceMaxBytes)

	api := engine.Group("/api/v1")
	api.GET("/auth/discord/login", authHandler.DiscordLogin)
	api.GET("/auth/discord/callback", authHandler.DiscordCallback)

	protected := api.Group("")
	protected.Use(appmiddleware.Authentication(dependencies.Auth))
	protected.POST("/auth/logout", authHandler.Logout)
	protected.Use(appmiddleware.ResolvePermissions(dependencies.Admin))
	protected.GET("/auth/me", authHandler.Me)
	protected.GET("/options", appmiddleware.Require(dependencies.Policy, authz.ReadMetadata), adminHandler.ListOptions)
	protected.PATCH("/options/:kind", appmiddleware.Require(dependencies.Policy, authz.ReadMetadata), adminHandler.UpdateOptionList)
	protected.GET("/role-permissions", appmiddleware.Require(dependencies.Policy, authz.WriteUserRoles), adminHandler.ListRolePermissions)
	protected.PATCH("/role-permissions/:role", appmiddleware.Require(dependencies.Policy, authz.WriteUserRoles), adminHandler.UpdateRolePermissions)
	if dependencies.Password != nil {
		passwords := handler.NewPasswordHandler(dependencies.Password, authHandler)
		api.POST("/auth/password/login", passwords.RequireOrigin, passwords.Login)
		protected.PATCH("/auth/password", passwords.RequireOrigin, passwords.Set)
		protected.POST("/users/:id/temporary-password", passwords.RequireOrigin, passwords.IssueTemporary)
		protected.POST("/auth/passkey/remove", passwords.RequireOrigin, passwords.RemovePasskey)
	}
	if dependencies.Passkey != nil {
		passkeys := handler.NewPasskeyHandler(dependencies.Passkey, authHandler)
		login := api.Group("/auth/passkey/login", passkeys.RequireOrigin)
		login.POST("/begin", passkeys.BeginLogin)
		login.POST("/finish", passkeys.FinishLogin)
		register := protected.Group("/auth/passkey/register", passkeys.RequireOrigin)
		register.POST("/begin", passkeys.BeginRegistration)
		register.POST("/finish", passkeys.FinishRegistration)
		protected.PATCH("/users/:id/police-id", passkeys.RequireOrigin, passkeys.SetPoliceID)
		protected.DELETE("/users/:id/passkey", passkeys.RequireOrigin, passkeys.ResetPasskey)
	}

	protected.GET("/members", appmiddleware.Require(dependencies.Policy, authz.ReadMembers), memberHandler.List)
	protected.POST("/members", appmiddleware.Require(dependencies.Policy, authz.WriteMembers), memberHandler.Create)
	protected.POST("/members/bulk", appmiddleware.Require(dependencies.Policy, authz.WriteMembers), memberHandler.BulkCreate)
	protected.GET("/members/by-police-id/:policeId/summary", appmiddleware.Require(dependencies.Policy, authz.ReadMembers), penaltyHandler.MemberSummary)
	protected.GET("/members/:id", appmiddleware.Require(dependencies.Policy, authz.ReadMembers), memberHandler.Get)
	protected.PATCH("/members/:id", appmiddleware.Require(dependencies.Policy, authz.WriteMembers), memberHandler.Update)
	protected.PATCH("/members/:id/status", appmiddleware.Require(dependencies.Policy, authz.WriteMembers), memberHandler.UpdateStatus)
	protected.DELETE("/members/:id", appmiddleware.Require(dependencies.Policy, authz.DeleteMembers), memberHandler.Delete)
	protected.GET("/members/:id/penalties", appmiddleware.Require(dependencies.Policy, authz.ReadPenalties), penaltyHandler.MemberPenalties)

	protected.GET("/penalty-types", appmiddleware.Require(dependencies.Policy, authz.ReadPenaltyTypes), penaltyHandler.ListTypes)
	protected.POST("/penalty-types", appmiddleware.Require(dependencies.Policy, authz.WritePenaltyTypes), penaltyHandler.CreateType)
	protected.PATCH("/penalty-types/:id", appmiddleware.Require(dependencies.Policy, authz.WritePenaltyTypes), penaltyHandler.UpdateType)
	protected.DELETE("/penalty-types/:id", appmiddleware.Require(dependencies.Policy, authz.WritePenaltyTypes), penaltyHandler.DeleteType)
	protected.POST("/penalties", appmiddleware.Require(dependencies.Policy, authz.WritePenalties), penaltyHandler.Create)
	protected.GET("/penalties/:id", appmiddleware.Require(dependencies.Policy, authz.ReadPenalties), penaltyHandler.Get)
	protected.POST("/penalties/:id/pardon", appmiddleware.Require(dependencies.Policy, authz.PardonPenalties), penaltyHandler.Pardon)
	protected.GET("/evidence/:id", appmiddleware.Require(dependencies.Policy, authz.ReadEvidence), penaltyHandler.Evidence)

	protected.GET("/penalty-rules", appmiddleware.Require(dependencies.Policy, authz.ReadCatalog), adminHandler.ListRules)
	protected.POST("/penalty-rules", appmiddleware.Require(dependencies.Policy, authz.WriteCatalog), adminHandler.CreateRule)
	protected.PATCH("/penalty-rules/:id", appmiddleware.Require(dependencies.Policy, authz.WriteCatalog), adminHandler.UpdateRule)
	protected.DELETE("/penalty-rules/:id", appmiddleware.Require(dependencies.Policy, authz.WriteCatalog), adminHandler.DeleteRule)
	protected.GET("/users", appmiddleware.Require(dependencies.Policy, authz.ReadUsers), adminHandler.ListUsers)
	protected.POST("/users", appmiddleware.Require(dependencies.Policy, authz.WriteUserRoles), adminHandler.CreateUser)
	protected.PATCH("/users/:id/role", appmiddleware.Require(dependencies.Policy, authz.WriteUserRoles), adminHandler.UpdateUserRole)
	protected.POST("/users/:id/deactivate", appmiddleware.Require(dependencies.Policy, authz.WriteUserRoles), adminHandler.DeactivateUser)
	protected.POST("/users/:id/reactivate", appmiddleware.Require(dependencies.Policy, authz.WriteUserRoles), adminHandler.ReactivateUser)
	protected.PATCH("/users/:id/name", appmiddleware.Require(dependencies.Policy, authz.WriteUserRoles), adminHandler.RenameUser)
	protected.GET("/audit-logs", appmiddleware.Require(dependencies.Policy, authz.ReadAudit), adminHandler.ListAuditLogs)
	protected.GET("/announcements", appmiddleware.Require(dependencies.Policy, authz.ReadAnnouncements), adminHandler.ListAnnouncements)
	protected.GET("/announcement-images/:id", appmiddleware.Require(dependencies.Policy, authz.ReadAnnouncements), adminHandler.AnnouncementImage)
	protected.POST("/announcements", appmiddleware.Require(dependencies.Policy, authz.WriteAnnouncements), adminHandler.CreateAnnouncement)
	protected.DELETE("/announcements/:id", appmiddleware.Require(dependencies.Policy, authz.WriteAnnouncements), adminHandler.DeleteAnnouncement)
	protected.GET("/metadata/departments", appmiddleware.Require(dependencies.Policy, authz.ReadMetadata), adminHandler.Departments)
}

// serveStaticFile serves one fixed file relative to the working directory, or 404 when it is absent.
func serveStaticFile(path string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, err := os.Stat(path); err != nil {
			response.Failure(c, http.StatusNotFound, "route not found", "NOT_FOUND", nil)
			return
		}
		revalidate(c)
		c.File(path)
	}
}

// revalidate makes browsers ask the server before reusing a static page. These files carry no
// Cache-Control otherwise, so a browser would guess a freshness window and keep showing the
// previous deploy. Unchanged files still answer 304, so nothing is downloaded again.
func revalidate(c *gin.Context) {
	c.Header("Cache-Control", "no-cache")
}
