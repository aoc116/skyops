package audit

import (
	"strconv"

	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) List(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil {
		response.BadRequest(c, "invalid page")
		return
	}

	pageSize, err := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if err != nil {
		response.BadRequest(c, "invalid page_size")
		return
	}

	result, err := h.service.List(
		c.Request.Context(),
		Query{
			Page:     page,
			PageSize: pageSize,
			Action:   c.Query("action"),
			Username: c.Query("username"),
		},
	)

	if err != nil {
		response.InternalError(c, "query audit logs failed")
		return
	}

	response.Success(c, result)
}
