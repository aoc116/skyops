package hardening

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func hardeningUserID(c *gin.Context) int64 {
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
	}

	return 0
}

func hardeningID(value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, notice("编号必须为正整数")
	}

	return id, nil
}

func bindingMessage(err error, fallback string) string {
	var fields validator.ValidationErrors
	if errors.As(err, &fields) && len(fields) > 0 {
		switch fields[0].StructField() {
		case "Name":
			if fields[0].Tag() == "max" {
				return "策略名称不能超过 128 个字符"
			}
			return "策略名称不能为空"
		case "Scope":
			return "策略作用范围无效，请选择全局或分组"
		case "OSType":
			return "请选择资产的操作系统类型"
		}
	}
	return fallback
}
func hardeningSuccess(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    data,
	})
}

func hardeningCreated(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, gin.H{
		"code":    0,
		"message": "created",
		"data":    data,
	})
}

func hardeningError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{
		"code":    status,
		"message": message,
		"data":    nil,
	})
}

func (h *Handler) ListPolicies(c *gin.Context) {
	result, err := h.service.ListPolicies(c.Request.Context())
	if err != nil {
		hardeningError(c, http.StatusInternalServerError, "读取加固策略失败")
		return
	}

	if result == nil {
		result = []models.HardeningPolicy{}
	}

	hardeningSuccess(c, result)
}

func (h *Handler) CreatePolicy(c *gin.Context) {
	userID := hardeningUserID(c)
	if userID <= 0 {
		hardeningError(c, http.StatusUnauthorized, "未登录")
		return
	}

	var request PolicyRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		hardeningError(c, http.StatusBadRequest, bindingMessage(err, "策略参数不正确，请检查字段类型和格式"))
		return
	}

	result, err := h.service.CreatePolicy(c.Request.Context(), userID, request)
	if err != nil {
		hardeningError(c, http.StatusBadRequest, sanitizeHardeningError(err))
		return
	}

	hardeningCreated(c, result)
}

func (h *Handler) UpdatePolicy(c *gin.Context) {
	userID := hardeningUserID(c)

	id, err := hardeningID(c.Param("id"))
	if err != nil {
		hardeningError(c, http.StatusBadRequest, "策略 ID 不正确")
		return
	}

	var request PolicyRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		hardeningError(c, http.StatusBadRequest, bindingMessage(err, "策略参数不正确，请检查字段类型和格式"))
		return
	}

	result, err := h.service.UpdatePolicy(c.Request.Context(), userID, id, request)
	if err != nil {
		hardeningError(c, http.StatusBadRequest, sanitizeHardeningError(err))
		return
	}

	hardeningSuccess(c, result)
}

func (h *Handler) DeletePolicy(c *gin.Context) {
	userID := hardeningUserID(c)

	id, err := hardeningID(c.Param("id"))
	if err != nil {
		hardeningError(c, http.StatusBadRequest, "策略 ID 不正确")
		return
	}

	if err := h.service.DeletePolicy(c.Request.Context(), userID, id); err != nil {
		hardeningError(c, http.StatusBadRequest, sanitizeHardeningError(err))
		return
	}

	hardeningSuccess(c, gin.H{"success": true})
}

func (h *Handler) Execute(c *gin.Context) {
	userID := hardeningUserID(c)

	assetID, err := hardeningID(c.Param("id"))
	if err != nil {
		hardeningError(c, http.StatusBadRequest, ErrHardeningAssetInvalid.Error())
		return
	}

	var request ExecuteHardeningRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		hardeningError(c, http.StatusBadRequest, bindingMessage(err, "加固参数不正确，请检查字段类型和格式"))
		return
	}

	result, err := h.service.Execute(c.Request.Context(), userID, assetID, request)
	if err != nil {
		hardeningError(c, http.StatusBadRequest, sanitizeHardeningError(err))
		return
	}

	hardeningCreated(c, result)
}

func (h *Handler) WindowsScript(c *gin.Context) {
	userID := hardeningUserID(c)

	assetID, err := hardeningID(c.Param("id"))
	if err != nil {
		hardeningError(c, http.StatusBadRequest, ErrHardeningAssetInvalid.Error())
		return
	}

	var request WindowsScriptRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		hardeningError(c, http.StatusBadRequest, "Windows 加固参数不正确")
		return
	}

	result, err := h.service.GenerateWindowsScript(c.Request.Context(), userID, assetID, request)
	if err != nil {
		hardeningError(c, http.StatusBadRequest, sanitizeHardeningError(err))
		return
	}

	c.Header("Cache-Control", "no-store")
	hardeningCreated(c, result)
}

func (h *Handler) VerifyConfirm(c *gin.Context) {
	userID := hardeningUserID(c)

	jobID, err := hardeningID(c.Param("job_id"))
	if err != nil {
		hardeningError(c, http.StatusBadRequest, "任务 ID 不正确")
		return
	}

	var request VerifyConfirmRequest
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&request); err != nil {
			hardeningError(c, http.StatusBadRequest, "验证参数不正确")
			return
		}
	}

	result, err := h.service.VerifyAndConfirm(c.Request.Context(), userID, jobID, request)
	if err != nil {
		hardeningError(c, http.StatusBadRequest, sanitizeHardeningError(err))
		return
	}

	hardeningSuccess(c, result)
}

func (h *Handler) Rollback(c *gin.Context) {
	userID := hardeningUserID(c)

	jobID, err := hardeningID(c.Param("job_id"))
	if err != nil {
		hardeningError(c, http.StatusBadRequest, "任务 ID 不正确")
		return
	}

	result, err := h.service.Rollback(c.Request.Context(), userID, jobID)
	if err != nil {
		hardeningError(c, http.StatusBadRequest, sanitizeHardeningError(err))
		return
	}

	hardeningSuccess(c, result)
}

func (h *Handler) ListAssetJobs(c *gin.Context) {
	userID := hardeningUserID(c)

	assetID, err := hardeningID(c.Param("id"))
	if err != nil {
		hardeningError(c, http.StatusBadRequest, ErrHardeningAssetInvalid.Error())
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))

	result, err := h.service.ListAssetJobs(c.Request.Context(), userID, assetID, page, pageSize)
	if err != nil {
		if errors.Is(err, ErrHardeningAccessDenied) {
			hardeningError(c, http.StatusForbidden, "无权访问该资产")
			return
		}

		if errors.Is(err, repository.ErrHardeningJobNotFound) {
			hardeningError(c, http.StatusNotFound, "加固任务不存在")
			return
		}

		hardeningError(c, http.StatusInternalServerError, "查询加固历史失败")
		return
	}

	hardeningSuccess(c, result)
}

func (h *Handler) RegisterRoutes(
	protected *gin.RouterGroup,
	permission func(string) gin.HandlerFunc,
) {
	policies := protected.Group("/hardening/policies")
	policies.GET("", permission("hardening.read"), h.ListPolicies)
	policies.POST("", permission("hardening.policy.write"), h.CreatePolicy)
	policies.PUT("/:id", permission("hardening.policy.write"), h.UpdatePolicy)
	policies.DELETE("/:id", permission("hardening.policy.write"), h.DeletePolicy)

	assets := protected.Group("/assets/:id/hardening")
	assets.POST("/execute", permission("hardening.execute"), h.Execute)
	assets.POST("/windows-script", permission("hardening.execute"), h.WindowsScript)
	assets.GET("/jobs", permission("hardening.read"), h.ListAssetJobs)

	jobs := protected.Group("/hardening/jobs")
	jobs.POST("/:job_id/verify-confirm", permission("hardening.execute"), h.VerifyConfirm)
	jobs.POST("/:job_id/rollback", permission("hardening.execute"), h.Rollback)
}
