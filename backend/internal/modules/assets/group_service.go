package assets

import (
	"context"
	"errors"
	"strings"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"gorm.io/gorm"
)

var ErrAssetGroupInvalid = repository.ErrAssetGroupInvalid

type AssetGroupAudit interface {
	RecordAssetGroupEvent(
		ctx context.Context,
		tx *gorm.DB,
		operatorID int64,
		action string,
		groupID int64,
		details map[string]any,
	) error
}

type AssetGroupService struct {
	repo  *repository.AssetGroupRepository
	audit AssetGroupAudit
}

func NewAssetGroupService(
	repo *repository.AssetGroupRepository,
	audit AssetGroupAudit,
) *AssetGroupService {
	return &AssetGroupService{repo: repo, audit: audit}
}

func (s *AssetGroupService) List(ctx context.Context) (*AssetGroupListResponse, error) {
	result, err := s.repo.ListWithStatistics(ctx)
	if err != nil {
		return nil, err
	}

	response := &AssetGroupListResponse{
		Groups:         make([]AssetGroupResponse, 0, len(result.Groups)),
		TotalCount:     result.TotalCount,
		UngroupedCount: result.UngroupedCount,
	}

	for _, group := range result.Groups {
		response.Groups = append(response.Groups, toAssetGroupResponse(group.AssetGroup, group.AssetCount))
	}

	return response, nil
}

func (s *AssetGroupService) Create(
	ctx context.Context,
	operatorID int64,
	request CreateAssetGroupRequest,
) (*AssetGroupResponse, error) {
	name := normalizeAssetGroupName(request.Name)
	color := normalizeAssetGroupColor(request.Color)

	if err := validateAssetGroupRequest(name, color); err != nil {
		return nil, err
	}

	group := &models.AssetGroup{
		Name:        name,
		Description: strings.TrimSpace(request.Description),
		Color:       color,
		SortOrder:   request.SortOrder,
	}

	if err := s.repo.Create(ctx, group); err != nil {
		return nil, err
	}

	if s.audit != nil {
		if err := s.audit.RecordAssetGroupEvent(
			ctx,
			s.repo.DB(),
			operatorID,
			"asset_group.create",
			group.ID,
			map[string]any{"name": group.Name},
		); err != nil {
			return nil, err
		}
	}

	response := toAssetGroupResponse(*group, 0)
	return &response, nil
}

func (s *AssetGroupService) Update(
	ctx context.Context,
	operatorID int64,
	id int64,
	request UpdateAssetGroupRequest,
) (*AssetGroupResponse, error) {
	if id <= 0 {
		return nil, repository.ErrAssetGroupInvalid
	}

	name := normalizeAssetGroupName(request.Name)
	color := normalizeAssetGroupColor(request.Color)

	if err := validateAssetGroupRequest(name, color); err != nil {
		return nil, err
	}

	group, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	group.Name = name
	group.Description = strings.TrimSpace(request.Description)
	group.Color = color
	group.SortOrder = request.SortOrder

	if err := s.repo.Update(ctx, group); err != nil {
		return nil, err
	}

	if s.audit != nil {
		if err := s.audit.RecordAssetGroupEvent(
			ctx,
			s.repo.DB(),
			operatorID,
			"asset_group.update",
			group.ID,
			map[string]any{"name": group.Name},
		); err != nil {
			return nil, err
		}
	}

	count, err := s.repo.CountAssets(ctx, &id)
	if err != nil {
		return nil, err
	}

	response := toAssetGroupResponse(*group, count)
	return &response, nil
}

func (s *AssetGroupService) Delete(
	ctx context.Context,
	operatorID int64,
	id int64,
) error {
	if id <= 0 {
		return repository.ErrAssetGroupInvalid
	}

	group, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	if s.audit == nil {
		return errors.New("asset group audit adapter unavailable")
	}

	return s.repo.DeleteWithAudit(
		ctx,
		id,
		func(tx *gorm.DB, moved int64) error {
			return s.audit.RecordAssetGroupEvent(
				ctx,
				tx,
				operatorID,
				"asset_group.delete",
				id,
				map[string]any{
					"name":               group.Name,
					"moved_to_ungrouped": moved,
					"assets_deleted":     false,
				},
			)
		},
	)
}

func (s *AssetGroupService) BatchMove(
	ctx context.Context,
	operatorID int64,
	request BatchGroupRequest,
) (*BatchGroupResponse, error) {
	if len(request.AssetIDs) == 0 || len(request.AssetIDs) > 1000 {
		return nil, repository.ErrAssetGroupInvalid
	}

	if request.GroupID != nil {
		if *request.GroupID <= 0 {
			return nil, repository.ErrAssetGroupInvalid
		}
		if _, err := s.repo.GetByID(ctx, *request.GroupID); err != nil {
			return nil, err
		}
	}

	if s.audit == nil {
		return nil, errors.New("asset group audit adapter unavailable")
	}

	updated, err := s.repo.MoveAssetsWithAudit(
		ctx,
		request.AssetIDs,
		request.GroupID,
		func(tx *gorm.DB, moved int64) error {
			groupID := int64(0)
			if request.GroupID != nil {
				groupID = *request.GroupID
			}
			return s.audit.RecordAssetGroupEvent(
				ctx,
				tx,
				operatorID,
				"asset_group.batch_move",
				groupID,
				map[string]any{
					"asset_ids":     request.AssetIDs,
					"updated_count": moved,
				},
			)
		},
	)
	if err != nil {
		return nil, err
	}

	return &BatchGroupResponse{
		UpdatedCount: updated,
		GroupID:      request.GroupID,
	}, nil
}

func IsAssetGroupNotFound(err error) bool {
	return errors.Is(err, repository.ErrAssetGroupNotFound) ||
		errors.Is(err, gorm.ErrRecordNotFound)
}
