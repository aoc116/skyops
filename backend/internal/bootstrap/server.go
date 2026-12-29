package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/config"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/database"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/audit"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/auth"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/credentials"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Server struct {
	engine *gin.Engine
	config *config.Config
	db     *gorm.DB
	logger *slog.Logger

	version string
	commit  string

	jwtManager *security.JWTManager
}

func NewServer(
	cfg *config.Config,
	db *gorm.DB,
	appLogger *slog.Logger,
	version string,
	commit string,
) (*Server, error) {
	if cfg == nil || db == nil {
		return nil, errors.New("configuration and database are required")
	}

	masterKey, err := security.LoadMasterKey(os.Getenv("MASTER_KEY"))
	if err != nil {
		return nil, fmt.Errorf("load MASTER_KEY: %w", err)
	}

	encryptor, err := security.NewAESGCM(masterKey)
	if err != nil {
		return nil, err
	}

	jwtSecret := []byte(os.Getenv("JWT_SECRET"))

	if len(jwtSecret) < 32 {
		return nil, errors.New("JWT_SECRET must contain at least 32 bytes")
	}

	jwtManager, err := security.NewJWTManager(
		jwtSecret,
		cfg.App.Name,
		15*time.Minute,
		7*24*time.Hour,
	)
	if err != nil {
		return nil, err
	}

	userRepo := repository.NewUserRepository(db)
	roleRepo := repository.NewRoleRepository(db)
	credentialRepo := repository.NewCredentialRepository(db)
	auditRepo := repository.NewAuditRepository(db)
	sessionRepo := repository.NewAuthSessionRepository(db)

	authService := auth.NewService(
		db,
		userRepo,
		roleRepo,
		sessionRepo,
		auditRepo,
		jwtManager,
	)

	credentialService := credentials.NewService(
		credentialRepo,
		encryptor,
	)

	auditService := audit.NewService(auditRepo)

	bootstrapTimeout := 30 * time.Second
	ctx, cancel := timeLimitContext(bootstrapTimeout)
	defer cancel()

	if err := authService.InitializeAdmin(
		ctx,
		os.Getenv("BOOTSTRAP_ADMIN_USERNAME"),
		os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"),
		os.Getenv("BOOTSTRAP_ADMIN_EMAIL"),
	); err != nil {
		return nil, fmt.Errorf("initialize administrator: %w", err)
	}

	if cfg.App.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	} else {
		gin.SetMode(gin.DebugMode)
	}

	engine := gin.New()

	s := &Server{
		engine:     engine,
		config:     cfg,
		db:         db,
		logger:     appLogger,
		version:    version,
		commit:     commit,
		jwtManager: jwtManager,
	}

	s.registerMiddleware(auditRepo)
	s.registerRoutes(
		auth.NewHandler(authService),
		credentials.NewHandler(credentialService),
		audit.NewHandler(auditService),
		roleRepo,
	)

	return s, nil
}

func timeLimitContext(timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), timeout)
}

func (s *Server) Handler() http.Handler {
	return s.engine
}

func (s *Server) HTTPServer() *http.Server {
	return &http.Server{
		Addr:              s.config.Address(),
		Handler:           s.engine,
		ReadTimeout:       s.config.Server.ReadTimeout,
		WriteTimeout:      s.config.Server.WriteTimeout,
		IdleTimeout:       s.config.Server.IdleTimeout,
		ReadHeaderTimeout: 10 * time.Second,
	}
}

func (s *Server) registerMiddleware(
	auditRepo *repository.AuditRepository,
) {
	s.engine.Use(gin.Recovery())

	s.engine.Use(func(c *gin.Context) {
		requestID := c.GetHeader("X-Request-ID")

		if requestID == "" {
			requestID = uuid.NewString()
		}

		c.Set("request_id", requestID)
		c.Header("X-Request-ID", requestID)

		start := time.Now()
		c.Next()

		if s.logger != nil {
			s.logger.Info(
				"http request",
				"request_id", requestID,
				"method", c.Request.Method,
				"path", c.Request.URL.Path,
				"status", c.Writer.Status(),
				"latency", time.Since(start).String(),
				"client_ip", c.ClientIP(),
			)
		}
	})

	s.engine.Use(func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		c.Header("Cache-Control", "no-store")
		c.Next()
	})

	s.engine.Use(security.AuditMiddleware(auditRepo, s.logger))
}

func (s *Server) registerRoutes(
	authHandler *auth.Handler,
	credentialHandler *credentials.Handler,
	auditHandler *audit.Handler,
	roleRepo *repository.RoleRepository,
) {
	api := s.engine.Group("/api/v1")

	api.GET("/health", s.healthHandler)
	api.GET("/version", s.versionHandler)

	authRoutes := api.Group("/auth")
	{
		authRoutes.POST("/login", authHandler.Login)
		authRoutes.POST("/refresh", authHandler.Refresh)
	}

	protected := api.Group("")
	protected.Use(security.JWTAuth(s.jwtManager))
	{
		protected.POST("/auth/logout", authHandler.Logout)
		protected.GET("/auth/me", authHandler.Me)
		protected.PUT("/auth/password", authHandler.ChangePassword)

		credentialRoutes := protected.Group("/credentials")
		credentialRoutes.Use(security.RequirePermission(roleRepo, "credentials.use"))
		{
			credentialRoutes.GET("", credentialHandler.List)
			credentialRoutes.GET("/:id", credentialHandler.Get)
		}

		credentialWrite := protected.Group("/credentials")
		credentialWrite.Use(security.RequirePermission(roleRepo, "credentials.write"))
		{
			credentialWrite.POST("", credentialHandler.Create)
			credentialWrite.PUT("/:id", credentialHandler.Update)
			credentialWrite.DELETE("/:id", credentialHandler.Delete)
		}

		auditRoutes := protected.Group("/audit")
		auditRoutes.Use(security.RequirePermission(roleRepo, "audit.read"))
		{
			auditRoutes.GET("/logs", auditHandler.List)
		}
	}
}

func (s *Server) healthHandler(c *gin.Context) {
	ctx := c.Request.Context()

	if err := database.Ping(ctx, s.db); err != nil {
		if s.logger != nil {
			s.logger.Error("database health check failed", "error", err)
		}

		response.ServiceUnavailable(c, "database unavailable")
		return
	}

	response.Success(c, gin.H{
		"status":   "healthy",
		"database": "connected",
		"time":     time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) versionHandler(c *gin.Context) {
	response.Success(c, gin.H{
		"name":        s.config.App.Name,
		"version":     s.version,
		"commit":      s.commit,
		"environment": s.config.App.Environment,
		"go_version": "1.23+",
	})
}
