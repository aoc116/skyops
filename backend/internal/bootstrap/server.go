package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	assetmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
	auditmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/audit"
	authmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/auth"
	cdnmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/cdn"
	credentialmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/credentials"
	hardeningmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/hardening"
	panelmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/panels"
	relaymodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/relays"
	remotemodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/remote"

	cdnprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/cdn"
	skycdnprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/cdn/skycdn"
	panelprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/panel"
	btprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/panel/bt"
	onepanelprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/panel/onepanel"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/config"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/database"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
	guacdprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote/guacd"
	sshprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote/ssh"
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

	jwtManager  *security.JWTManager
	authService *authmodule.Service

	ticketCleanupStop    chan struct{}
	rdpTicketCleanupStop chan struct{}
	monitorClose         func()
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

	masterKey, err := security.LoadMasterKeyStrict(os.Getenv("MASTER_KEY"))
	if err != nil {
		return nil, fmt.Errorf("load MASTER_KEY: %w", err)
	}

	encryptor, err := security.NewAESGCM(masterKey)
	if err != nil {
		return nil, err
	}

	jwtSecret, err := security.LoadJWTSecret(os.Getenv("JWT_SECRET"))
	if err != nil {
		return nil, err
	}

	jwtIssuer := strings.TrimSpace(os.Getenv("JWT_ISSUER"))
	if jwtIssuer == "" {
		// Keep the historical issuer so existing sessions remain valid after rebrand.
		jwtIssuer = "xiagaoxiagmu"
	}

	jwtManager, err := security.NewJWTManager(
		jwtSecret,
		jwtIssuer,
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
	assetRepo := repository.NewAssetRepository(db)

	authService := authmodule.NewService(
		db,
		userRepo,
		roleRepo,
		sessionRepo,
		auditRepo,
		jwtManager,
		encryptor,
	)

	credentialService := credentialmodule.NewService(
		credentialRepo,
		encryptor,
	)

	auditService := auditmodule.NewService(auditRepo)

	assetService := assetmodule.NewService(
		assetRepo,
		credentialRepo,
		userRepo,
		roleRepo,
	)

	assetGroupRepo := repository.NewAssetGroupRepository(db)
	assetService.SetAssetGroups(assetGroupRepo)
	assetGroupAuditAdapter := newAssetGroupAuditAdapter()
	assetGroupService := assetmodule.NewAssetGroupService(
		assetGroupRepo,
		assetGroupAuditAdapter,
	)
	assetGroupHandler := assetmodule.NewAssetGroupHandler(assetGroupService)

	bootstrapContext, bootstrapCancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer bootstrapCancel()

	if err := authService.InitializeAdmin(
		bootstrapContext,
		os.Getenv("BOOTSTRAP_ADMIN_USERNAME"),
		os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"),
		os.Getenv("BOOTSTRAP_ADMIN_EMAIL"),
	); err != nil {
		return nil, fmt.Errorf("initialize administrator: %w", err)
	}

	relayRepo := repository.NewRelayNodeRepository(db)
	relayService := relaymodule.NewService(relayRepo)

	// Remote Gateway Registry.
	remoteRegistry := remote.NewRegistry()

	if err := remoteRegistry.Register(
		"ssh",
		func() remote.RemoteGateway {
			return sshprovider.NewClient()
		},
	); err != nil {
		return nil, fmt.Errorf("register SSH gateway: %w", err)
	}

	ticketManager := remotemodule.NewTicketManager(
		30*time.Second,
		10000,
	)

	metricsRepository := repository.NewAssetMetricsRepository(db)
	metricsRunner := assetmodule.NewSSHMetricsRunnerAdapter(sshMetricsDialer{
		assets:      assetRepo,
		credentials: credentialService,
	})
	metricsCollector := assetmodule.NewLinuxMetricsCollectorWithTimeout(
		metricsRunner,
		9*time.Second,
	)
	assetService.SetLinuxMetricsCoordinator(
		assetmodule.NewLinuxMetricsCoordinator(metricsCollector, metricsRepository),
	)
	assetService.SetLinuxMetricsStore(metricsRepository)

	rdpProvider := guacdprovider.NewClient()

	rdpTicketManager := remotemodule.NewRDPTicketManager(
		30*time.Second,
		10000,
	)

	rdpService := remotemodule.NewRDPService(
		assetService,
		credentialService,
		relayService,
		rdpProvider,
		rdpTicketManager,
		auditRepo,
	)

	remoteService := remotemodule.NewService(
		assetService,
		credentialService,
		remoteRegistry,
		auditRepo,
		ticketManager,
	)

	sftpService := remotemodule.NewSFTPService(
		remoteService,
		remotemodule.SFTPConfig{
			MaxUploadBytes:   remotemodule.DefaultMaxUploadBytes,
			MaxTextBytes:     remotemodule.DefaultMaxTextBytes,
			MaxDownloadBytes: remotemodule.DefaultMaxDownloadBytes,
		},
	)

	// Panel Provider Registry.
	panelRegistry := panelprovider.NewRegistry()

	if err := panelRegistry.Register(
		"bt",
		btprovider.NewClient,
	); err != nil {
		return nil, fmt.Errorf("register BT provider: %w", err)
	}

	if err := panelRegistry.Register(
		"1panel",
		onepanelprovider.NewClient,
	); err != nil {
		return nil, fmt.Errorf("register 1Panel provider: %w", err)
	}

	panelService := panelmodule.NewService(
		assetService,
		credentialService,
		panelRegistry,
		auditRepo,
	)

	// CDN Provider Registry.
	cdnRegistry := cdnprovider.NewRegistry()

	if err := cdnRegistry.Register(
		"skycdn",
		skycdnprovider.NewClient,
	); err != nil {
		return nil, fmt.Errorf("register SKYCDN provider: %w", err)
	}

	cdnService := cdnmodule.NewService(
		assetService,
		credentialService,
		cdnRegistry,
		auditRepo,
	)

	if cfg.App.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	} else {
		gin.SetMode(gin.DebugMode)
	}

	engine := gin.New()
	trusted := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES"))
	if trusted == "" {
		_ = engine.SetTrustedProxies([]string{"127.0.0.1", "::1"})
	} else {
		_ = engine.SetTrustedProxies(strings.Split(trusted, ","))
	}

	ticketCleanupStop := make(chan struct{})
	rdpTicketCleanupStop := make(chan struct{})

	server := &Server{
		engine:               engine,
		config:               cfg,
		db:                   db,
		logger:               appLogger,
		version:              version,
		commit:               commit,
		jwtManager:           jwtManager,
		authService:          authService,
		ticketCleanupStop:    ticketCleanupStop,
		rdpTicketCleanupStop: rdpTicketCleanupStop,
	}

	hardeningRepo := repository.NewHardeningRepository(db)

	hardeningAssets := hardeningAssetAdapter{
		assets: assetService,
		repo:   assetRepo,
	}
	hardeningCredentials := hardeningCredentialAdapter{
		credentials: credentialService,
		repo:        credentialRepo,
		encryptor:   encryptor,
	}
	hardeningRemote := hardeningRemoteAdapter{
		assets:      hardeningAssets,
		credentials: hardeningCredentials,
		repo:        credentialRepo,
	}
	hardeningAudit := hardeningAuditAdapter{audit: auditRepo}
	hardeningCommit := hardeningCommitter{
		db:        db,
		encryptor: encryptor,
	}

	hardeningService := hardeningmodule.NewService(
		hardeningRepo,
		hardeningAssets,
		hardeningCredentials,
		hardeningRemote,
		hardeningAudit,
		hardeningCommit,
	)
	hardeningHandler := hardeningmodule.NewHandler(hardeningService)

	server.registerMiddleware(auditRepo)

	server.registerRoutes(
		authmodule.NewHandler(authService),
		credentialmodule.NewHandler(credentialService),
		auditmodule.NewHandler(auditService),
		assetmodule.NewHandler(assetService),
		remotemodule.NewHandler(remoteService),
		remotemodule.NewSFTPHandler(sftpService),
		remotemodule.NewRDPHandler(rdpService),
		relaymodule.NewHandler(relayService),
		panelmodule.NewHandler(panelService),
		cdnmodule.NewHandler(cdnService),
		hardeningHandler,
		assetGroupHandler,
		roleRepo,
	)

	go ticketManager.RunCleanup(
		ticketCleanupStop,
		10*time.Second,
	)

	go rdpTicketManager.RunCleanup(
		rdpTicketCleanupStop,
		10*time.Second,
	)

	if appLogger != nil {
		appLogger.Info(
			"providers registered",
			"remote", []string{"ssh", "rdp-guacd"},
			"relays", "multi-region",
			"panels", []string{"bt", "1panel"},
			"cdn", []string{"skycdn"},
		)
	}

	monitorClose, err := server.attachMonitor(
		context.Background(),
		assetService,
		func(ctx context.Context, id int64) error {
			_, probeErr := relayService.Probe(ctx, id)
			return probeErr
		},
		roleRepo,
	)
	if err != nil {
		server.Close()
		return nil, fmt.Errorf("start monitor scheduler: %w", err)
	}
	server.monitorClose = monitorClose

	server.attachBatch15(assetService, roleRepo)

	return server, nil
}

func (s *Server) Handler() http.Handler {
	return s.engine
}

func (s *Server) HTTPServer() *http.Server {
	return &http.Server{
		Addr:              s.config.Address(),
		Handler:           s.engine,
		ReadTimeout:       s.config.Server.ReadTimeout,
		WriteTimeout:      0,
		IdleTimeout:       s.config.Server.IdleTimeout,
		ReadHeaderTimeout: 10 * time.Second,
	}
}

func (s *Server) Close() {
	if s.monitorClose != nil {
		s.monitorClose()
		s.monitorClose = nil
	}
	if s.ticketCleanupStop != nil {
		close(s.ticketCleanupStop)
		s.ticketCleanupStop = nil
	}

	if s.rdpTicketCleanupStop != nil {
		close(s.rdpTicketCleanupStop)
		s.rdpTicketCleanupStop = nil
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
		c.Header(
			"Referrer-Policy",
			"strict-origin-when-cross-origin",
		)
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
			c.Header("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		c.Next()
	})

	s.engine.Use(
		security.AuditMiddleware(auditRepo, s.logger),
	)
}

func (s *Server) registerRoutes(
	authHandler *authmodule.Handler,
	credentialHandler *credentialmodule.Handler,
	auditHandler *auditmodule.Handler,
	assetHandler *assetmodule.Handler,
	remoteHandler *remotemodule.Handler,
	sftpHandler *remotemodule.SFTPHandler,
	rdpHandler *remotemodule.RDPHandler,
	relayHandler *relaymodule.Handler,
	panelHandler *panelmodule.Handler,
	cdnHandler *cdnmodule.Handler,
	hardeningHandler *hardeningmodule.Handler,
	assetGroupHandler *assetmodule.AssetGroupHandler,
	roleRepo *repository.RoleRepository,
) {
	api := s.engine.Group("/api/v1")

	api.GET("/health", s.healthHandler)
	api.GET("/version", s.versionHandler)

	authRoutes := api.Group("/auth")
	{
		authRoutes.POST("/login", authHandler.Login)
		authRoutes.POST("/mfa/verify", authHandler.VerifyMFA)
		authRoutes.POST("/refresh", authHandler.Refresh)
	}

	protected := api.Group("")
	protected.Use(security.JWTAuthWithSession(s.jwtManager, s.authService))
	secondaryGuard := security.NewSecondaryGuard()

	{
		protected.POST("/auth/logout", authHandler.Logout)
		protected.GET("/auth/me", authHandler.Me)
		protected.PUT("/auth/password", authHandler.ChangePassword)
		protected.PUT("/auth/secondary-password", authHandler.UpdateSecondaryPassword(secondaryGuard))
		protected.POST("/auth/mfa/enroll", authHandler.EnrollMFA)
		protected.POST("/auth/mfa/confirm", authHandler.ConfirmMFA)
		protected.POST("/auth/mfa/disable", authHandler.DisableMFA)

		// Asset read.
		assetRead := protected.Group("/assets")
		assetRead.Use(
			security.RequirePermission(roleRepo, "assets.read"),
		)
		{
			assetRead.GET("", assetHandler.List)
			assetRead.GET("/:id", assetHandler.Get)
			assetRead.GET("/:id/health", assetHandler.Health)
		}

		assetProbe := protected.Group("/assets")
		assetProbe.Use(
			security.RequirePermission(roleRepo, "assets.read"),
			security.RequirePermission(roleRepo, "credentials.use"),
		)
		{
			assetProbe.POST("/:id/test", assetHandler.TestConnection)
			assetProbe.POST("/:id/health-check", assetHandler.TestConnection)
		}

		// Asset write.
		assetWrite := protected.Group("/assets")
		assetWrite.Use(
			security.RequirePermission(roleRepo, "assets.write"),
		)
		{
			assetWrite.POST("", assetHandler.Create)
			assetWrite.PUT("/:id", assetHandler.Update)
			assetWrite.DELETE("/:id", assetHandler.Delete)
			assetWrite.PUT("/:id/credentials", assetHandler.BindCredential)
		}

		assetGroupHandler.RegisterRoutes(
			protected,
			func(code string) gin.HandlerFunc {
				return security.RequirePermission(roleRepo, code)
			},
		)

		assetCredentialRead := protected.Group("/assets")
		assetCredentialRead.Use(
			security.RequirePermission(roleRepo, "assets.read"),
			security.RequirePermission(roleRepo, "credentials.use"),
		)
		{
			assetCredentialRead.GET(
				"/:id/credentials",
				assetHandler.GetCredentialMetadata,
			)
		}

		// Credentials.
		credentialRead := protected.Group("/credentials")
		credentialRead.Use(
			security.RequirePermission(roleRepo, "credentials.use"),
		)
		{
			credentialRead.GET("", credentialHandler.List)
			credentialRead.GET("/:id", credentialHandler.Get)
			credentialRead.POST("/:id/reveal", credentialHandler.Reveal(secondaryGuard))
		}

		credentialWrite := protected.Group("/credentials")
		credentialWrite.Use(
			security.RequirePermission(roleRepo, "credentials.write"),
		)
		{
			credentialWrite.POST("", credentialHandler.Create)
			credentialWrite.PUT("/:id", credentialHandler.Update)
			credentialWrite.DELETE("/:id", credentialHandler.Delete)
		}

		// Audit.
		auditRoutes := protected.Group("/audit")
		auditRoutes.Use(
			security.RequirePermission(roleRepo, "audit.read"),
		)
		{
			auditRoutes.GET("/logs", auditHandler.List)
		}

		// SSH command execution.
		remoteExec := protected.Group("/remote")
		remoteExec.Use(
			security.RequirePermission(roleRepo, "remote.exec"),
		)
		{
			remoteExec.POST("/:asset_id/exec", remoteHandler.Exec)
		}

		// SSH terminal.
		remoteTerminal := protected.Group("/remote")
		remoteTerminal.Use(
			security.RequirePermission(roleRepo, "remote.terminal"),
		)
		{
			remoteTerminal.POST(
				"/:asset_id/terminal/ticket",
				remoteHandler.CreateTerminalTicket,
			)
		}

		// SFTP read.
		remoteFileRead := protected.Group("/remote")
		remoteFileRead.Use(
			security.RequirePermission(roleRepo, "remote.files.read"),
		)
		{
			remoteFileRead.GET("/:asset_id/files", sftpHandler.List)
			remoteFileRead.GET("/:asset_id/files/download", sftpHandler.Download)
			remoteFileRead.GET("/:asset_id/files/content", sftpHandler.ReadText)
		}

		// SFTP write.
		remoteFileWrite := protected.Group("/remote")
		remoteFileWrite.Use(
			security.RequirePermission(roleRepo, "remote.files.write"),
		)
		{
			remoteFileWrite.POST("/:asset_id/files/upload", sftpHandler.Upload)
			remoteFileWrite.PUT("/:asset_id/files/content", sftpHandler.WriteText)
			remoteFileWrite.POST("/:asset_id/files/mkdir", sftpHandler.Mkdir)
			remoteFileWrite.POST("/:asset_id/files/rename", sftpHandler.Rename)
			remoteFileWrite.DELETE("/:asset_id/files", sftpHandler.Delete)
		}

		remoteRDP := protected.Group("/remote")
		remoteRDP.Use(
			security.RequirePermission(roleRepo, "remote.rdp"),
		)
		{
			remoteRDP.POST(
				"/:asset_id/rdp/ticket",
				rdpHandler.CreateTicket,
			)
		}

		relayRead := protected.Group("/relays")
		relayRead.Use(
			security.RequirePermission(roleRepo, "relay.read"),
		)
		{
			relayRead.GET("", relayHandler.List)
			relayRead.GET("/:id", relayHandler.Get)
		}

		relayWrite := protected.Group("/relays")
		relayWrite.Use(
			security.RequirePermission(roleRepo, "relay.write"),
		)
		{
			relayWrite.POST("", relayHandler.Create)
			relayWrite.PUT("/:id", relayHandler.Update)
			relayWrite.DELETE("/:id", relayHandler.Delete)
			relayWrite.POST("/:id/probe", relayHandler.Probe)
		}

		// Panel read.
		panelRead := protected.Group("/panels")
		panelRead.Use(
			security.RequirePermission(roleRepo, "panels.read"),
		)
		{
			panelRead.GET("/:asset_id/info", panelHandler.Info)
			panelRead.GET("/:asset_id/health", panelHandler.Health)
			panelRead.GET("/:asset_id/sites", panelHandler.ListSites)
			panelRead.GET("/:asset_id/certs", panelHandler.ListCerts)
			panelRead.GET("/:asset_id/services", panelHandler.ListServices)
			panelRead.GET("/:asset_id/containers", panelHandler.ListContainers)
			panelRead.GET("/:asset_id/capabilities", panelHandler.Capabilities)
		}

		// Panel write.
		panelWrite := protected.Group("/panels")
		panelWrite.Use(
			security.RequirePermission(roleRepo, "panels.write"),
		)
		{
			panelWrite.POST("/:asset_id/sites", panelHandler.CreateSite)
			panelWrite.DELETE("/:asset_id/sites/:site_id", panelHandler.DeleteSite)
			panelWrite.POST(
				"/:asset_id/services/:name/restart",
				panelHandler.RestartService,
			)
			panelWrite.POST(
				"/:asset_id/containers/:container_id/:action",
				panelHandler.ContainerAction,
			)
		}

		// CDN read.
		cdnRead := protected.Group("/cdn")
		cdnRead.Use(
			security.RequirePermission(roleRepo, "cdn.read"),
		)
		{
			cdnRead.GET("/:asset_id/health", cdnHandler.Health)
			cdnRead.GET("/:asset_id/capabilities", cdnHandler.Capabilities)
			cdnRead.GET("/:asset_id/nodes", cdnHandler.Nodes)
			cdnRead.GET("/:asset_id/domains", cdnHandler.Domains)
			cdnRead.GET("/:asset_id/certs", cdnHandler.Certificates)
			cdnRead.GET("/:asset_id/protection", cdnHandler.GetProtection)
		}

		hardeningHandler.RegisterRoutes(
			protected,
			func(code string) gin.HandlerFunc {
				return security.RequirePermission(roleRepo, code)
			},
		)

		// CDN write.
		cdnWrite := protected.Group("/cdn")
		cdnWrite.Use(
			security.RequirePermission(roleRepo, "cdn.write"),
		)
		{
			cdnWrite.POST("/:asset_id/domains", cdnHandler.CreateDomain)
			cdnWrite.PUT("/:asset_id/domains/:domain_id", cdnHandler.UpdateDomain)
			cdnWrite.DELETE("/:asset_id/domains/:domain_id", cdnHandler.DeleteDomain)

			cdnWrite.POST("/:asset_id/cache/purge", cdnHandler.PurgeCache)
			cdnWrite.POST("/:asset_id/cache/preheat", cdnHandler.PreheatCache)

			cdnWrite.PUT("/:asset_id/protection", cdnHandler.UpdateProtection)
		}
	}

	// One-time-ticket WebSocket terminal.
	s.engine.GET("/ws/terminal", remoteHandler.WebSocketTerminal)
	s.engine.GET("/ws/rdp", rdpHandler.WebSocketRDP)
}

func (s *Server) healthHandler(c *gin.Context) {
	if err := database.Ping(c.Request.Context(), s.db); err != nil {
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
		"status": "healthy",
	})
}

func (s *Server) versionHandler(c *gin.Context) {
	if strings.EqualFold(s.config.App.Environment, "production") {
		host, _, _ := strings.Cut(c.Request.RemoteAddr, ":")
		if host != "127.0.0.1" && host != "::1" && c.GetHeader("Authorization") == "" {
			response.Unauthorized(c, "authentication required")
			return
		}
	}
	response.Success(c, gin.H{
		"name":    s.config.App.Name,
		"version": s.version,
	})
}
