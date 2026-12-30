package assets

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/gin-gonic/gin"
)

type AssetGroupHandler struct {
	service *AssetGroupService
}

func NewAssetGroupHandler(service *AssetGroupService) *AssetGroupHandler {
	return &AssetGroupHandler{service: service}
}

func groupOperatorID(c *gin.Context) int64 {
	if id, ok := currentUserID(c); ok {
		return id
	}

	value, exists := c.Get(security.ContextUserID)
	if !exists {
		return 0
	}

	switch id := value.(type) {
	case int64:
		return id
	case int:
		return int64(id)
	case float64:
		return int64(id)
	default:
		return 0
	}
}

func groupIDParam(c *gin.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, repository.ErrAssetGroupInvalid
	}
	return id, nil
}

func groupSuccess(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    data,
	})
}

func groupCreated(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, gin.H{
		"code":    0,
		"message": "created",
		"data":    data,
	})
}

func groupError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{
		"code":    status,
		"message": message,
		"data":    nil,
	})
}

func handleAssetGroupError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, repository.ErrAssetGroupNotFound):
		groupError(c, http.StatusNotFound, "资产分组不存在")
	case errors.Is(err, repository.ErrAssetGroupDuplicate):
		groupError(c, http.StatusConflict, "资产分组名称已存在")
	case errors.Is(err, repository.ErrAssetGroupAssetsNotFound):
		groupError(c, http.StatusBadRequest, "部分资产不存在，请刷新资产列表")
	case errors.Is(err, repository.ErrAssetGroupInvalid):
		groupError(c, http.StatusBadRequest, "分组参数不正确")
	default:
		groupError(c, http.StatusInternalServerError, "资产分组操作失败")
	}
}

func (h *AssetGroupHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context())
	if err != nil {
		handleAssetGroupError(c, err)
		return
	}
	groupSuccess(c, result)
}

func (h *AssetGroupHandler) Create(c *gin.Context) {
	var request CreateAssetGroupRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		groupError(c, http.StatusBadRequest, "分组名称或参数不正确")
		return
	}

	result, err := h.service.Create(c.Request.Context(), groupOperatorID(c), request)
	if err != nil {
		handleAssetGroupError(c, err)
		return
	}
	groupCreated(c, result)
}

func (h *AssetGroupHandler) Update(c *gin.Context) {
	id, err := groupIDParam(c)
	if err != nil {
		handleAssetGroupError(c, err)
		return
	}

	var request UpdateAssetGroupRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		groupError(c, http.StatusBadRequest, "分组参数不正确")
		return
	}

	result, err := h.service.Update(c.Request.Context(), groupOperatorID(c), id, request)
	if err != nil {
		handleAssetGroupError(c, err)
		return
	}
	groupSuccess(c, result)
}

func (h *AssetGroupHandler) Delete(c *gin.Context) {
	id, err := groupIDParam(c)
	if err != nil {
		handleAssetGroupError(c, err)
		return
	}

	if err := h.service.Delete(c.Request.Context(), groupOperatorID(c), id); err != nil {
		handleAssetGroupError(c, err)
		return
	}

	groupSuccess(c, gin.H{
		"success":            true,
		"assets_deleted":     false,
		"moved_to_ungrouped": true,
	})
}

func (h *AssetGroupHandler) BatchMove(c *gin.Context) {
	var request BatchGroupRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		groupError(c, http.StatusBadRequest, "批量分组参数不正确")
		return
	}

	result, err := h.service.BatchMove(c.Request.Context(), groupOperatorID(c), request)
	if err != nil {
		handleAssetGroupError(c, err)
		return
	}
	groupSuccess(c, result)
}

func (h *AssetGroupHandler) RegisterRoutes(
	api *gin.RouterGroup,
	permission func(string) gin.HandlerFunc,
) {
	groups := api.Group("/asset-groups")

	groups.GET("", permission("assets.read"), h.List)
	groups.POST("", permission("assets.write"), h.Create)
	groups.PUT("/:id", permission("assets.write"), h.Update)
	groups.DELETE("/:id", permission("assets.write"), h.Delete)

	api.POST("/assets/batch-group", permission("assets.write"), h.BatchMove)
}
