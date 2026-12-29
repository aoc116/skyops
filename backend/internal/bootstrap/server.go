package bootstrap

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/config"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/database"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Server struct {
	engine  *gin.Engine
	config  *config.Config
	db      *gorm.DB
	logger  *slog.Logger
	version string
	commit  string
}

func NewServer(
	cfg *config.Config,
	db *gorm.DB,
	logger *slog.Logger,
	version string,
	commit string,
) *Server {
	if cfg.App.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	} else {
		gin.SetMode(gin.DebugMode)
	}

	engine := gin.New()

	server := &Server{
		engine:  engine,
		config:  cfg,
		db:      db,
		logger:  logger,
		version: version,
		commit:  commit,
	}

	server.registerMiddleware()
	server.registerRoutes()

	return server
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

func (s *Server) registerMiddleware() {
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
}

func (s *Server) registerRoutes() {
	api := s.engine.Group("/api/v1")

	api.GET("/health", s.healthHandler)
	api.GET("/version", s.versionHandler)
}

func (s *Server) healthHandler(c *gin.Context) {
	ctx := c.Request.Context()

	if err := database.Ping(ctx, s.db); err != nil {
		if s.logger != nil {
			s.logger.Error(
				"database health check failed",
				"error", err,
				"request_id", c.GetString("request_id"),
			)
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
