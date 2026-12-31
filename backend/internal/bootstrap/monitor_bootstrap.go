package bootstrap

import (
	"context"

	assetmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/monitor"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
)

// Attach only after the ordinary router middleware has been installed.
// The returned function owns the complete scheduler cancellation and wait.
func (s *Server) attachMonitor(
	parent context.Context,
	assets *assetmodule.Service,
	probeRelay func(context.Context, int64) error,
	permissions security.PermissionChecker,
) (func(), error) {
	store := monitor.NewSQLStore(s.db)
	scheduler, err := monitor.NewScheduler(store, monitor.AssetProbe(assets), monitor.RelayProbe(store, probeRelay), s.logger)
	if err != nil {
		return nil, err
	}
	if err := scheduler.Start(parent); err != nil {
		return nil, err
	}
	users := repository.NewUserRepository(s.db)
	global := func(ctx context.Context, userID int64) (bool, error) {
		user, err := users.GetByID(ctx, userID)
		if err != nil {
			return false, err
		}
		return user.Status == 1 && user.IsSuperuser, nil
	}
	handler := monitor.NewHandler(scheduler, store, assets, permissions, global)
	monitor.RegisterRoutes(s.engine, s.jwtManager, s.authService, permissions, handler)
	return scheduler.Close, nil
}
