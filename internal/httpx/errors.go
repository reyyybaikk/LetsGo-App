package httpx

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ErrorDetail struct {
	Code    string       `json:"code"`
	Message string       `json:"message"`
	Fields  []FieldError `json:"fields,omitempty"`
}

type ErrorResponse struct {
	Success   bool        `json:"success"`
	Message   string      `json:"message"`
	Error     ErrorDetail `json:"error"`
	RequestID string      `json:"request_id"`
}

// WriteError writes the API error shape while retaining the legacy top-level
// message field consumed by existing Android screens.
func WriteError(c *gin.Context, status int, code, message string) {
	c.JSON(status, ErrorResponse{
		Success: false,
		Message: message,
		Error: ErrorDetail{
			Code:    code,
			Message: message,
		},
		RequestID: c.GetString("request_id"),
	})
}

func WriteFieldErrors(c *gin.Context, status int, code, message string, fields []FieldError) {
	c.JSON(status, ErrorResponse{
		Success: false,
		Message: message,
		Error: ErrorDetail{
			Code:    code,
			Message: message,
			Fields:  fields,
		},
		RequestID: c.GetString("request_id"),
	})
}

func WriteInternalError(c *gin.Context) {
	WriteError(c, http.StatusInternalServerError, "internal_error", "Terjadi kesalahan internal.")
}
