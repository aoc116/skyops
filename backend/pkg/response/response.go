package response

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Envelope struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Data      any    `json:"data"`
	RequestID string `json:"request_id,omitempty"`
}

func Success(c *gin.Context, data any) {
	write(c, http.StatusOK, 0, "success", data)
}

func Created(c *gin.Context, data any) {
	write(c, http.StatusCreated, 0, "created", data)
}

func BadRequest(c *gin.Context, message string) {
	write(c, http.StatusBadRequest, 400, message, nil)
}

func Unauthorized(c *gin.Context, message string) {
	write(c, http.StatusUnauthorized, 401, message, nil)
}

func Forbidden(c *gin.Context, message string) {
	write(c, http.StatusForbidden, 403, message, nil)
}

func NotFound(c *gin.Context, message string) {
	write(c, http.StatusNotFound, 404, message, nil)
}

func Conflict(c *gin.Context, message string) {
	write(c, http.StatusConflict, 409, message, nil)
}

func InternalError(c *gin.Context, message string) {
	write(c, http.StatusInternalServerError, 500, message, nil)
}

func BadGateway(c *gin.Context, message string) {
	write(c, http.StatusBadGateway, 502, message, nil)
}

func ServiceUnavailable(c *gin.Context, message string) {
	write(c, http.StatusServiceUnavailable, 503, message, nil)
}

func write(
	c *gin.Context,
	httpStatus int,
	code int,
	message string,
	data any,
) {
	if data == nil {
		data = map[string]any{}
	}

	c.JSON(httpStatus, Envelope{
		Code:      code,
		Message:   message,
		Data:      data,
		RequestID: c.GetString("request_id"),
	})
}
