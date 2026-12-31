package bootstrap

import (
	"context"

	assetmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/batch15"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"gorm.io/gorm"
)

// Attach after normal authentication/audit middleware is installed.
// Existing Windows script/verify-confirm handlers are patched in-place;
// never register second handlers for those same routes.
func (s *Server) attachBatch15(assets *assetmodule.Service, permissions security.PermissionChecker) {
	audit := func(ctx context.Context, tx *gorm.DB, record security.AuditRecord) error {
		return repository.NewAuditRepository(tx).CreateAuditLog(ctx, record)
	}
	handler := batch15.NewHandler(s.db, audit, assetmodule.CreateBatch15Asset, assets.Batch15AllowedAssetIDs, permissions)
	batch15.RegisterRoutes(s.engine, s.jwtManager, s.authService, permissions, handler)
}
