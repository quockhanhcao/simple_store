package httpx

import (
	"errors"
	"log/slog"

	"github.com/gin-gonic/gin"
)

type APIError struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string
}

func (e *APIError) Error() string {
	return e.Code + ": " + e.Message
}

var (
	ErrNotFound         = &APIError{Status: 404, Code: "not_found", Message: "The requested resource was not found."}
	ErrMethodNotAllowed = &APIError{Status: 405, Code: "method_not_allowed", Message: "Method not allowed."}
	errInternal         = &APIError{Status: 500, Code: "internal", Message: "An unexpected error occurred."}
)

type envelope struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Fields  map[string]string `json:"fields,omitempty"`
	} `json:"error"`
}

func WriteError(c *gin.Context, e *APIError) {
	var env envelope
	env.Error.Code, env.Error.Message, env.Error.Fields = e.Code, e.Message, e.Fields
	c.AbortWithStatusJSON(e.Status, env)
}

func Abort(c *gin.Context, err error) {
	_ = c.Error(err)
	c.Abort()
}

func ErrorHandler(logger *slog.Logger, mapErr func(error) *APIError) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if len(c.Errors) == 0 {
			return
		}
		err := c.Errors.Last().Err
		ctx := c.Request.Context()
		if c.Writer.Written() {
			logger.ErrorContext(ctx, "error after response started", "err", err, "request_id", RequestIDFrom(ctx))
			return
		}
		apiErr := toAPIError(err, mapErr)
		if apiErr.Status >= 500 {
			logger.ErrorContext(ctx, "request failed", "err", err, "request_id", RequestIDFrom(ctx))
		}
		WriteError(c, apiErr)
	}
}

func toAPIError(err error, mapErr func(error) *APIError) *APIError {
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		return apiErr
	}
	if mapErr != nil {
		if apiErr := mapErr(err); apiErr != nil {
			return apiErr
		}
	}
	return errInternal
}
