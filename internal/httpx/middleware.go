package httpx

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/gin-gonic/gin"
)

type ctxKey struct{} // unexported type: no other package can collide with this key

const HeaderRequestID = "X-Request-ID"

// RequestID reuses a well-formed incoming X-Request-ID or generates one, stores it in the
// request context (services only get a context.Context) and echoes it in the response.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(HeaderRequestID)
		if !validRequestID(id) {
			id = rand.Text()
		}
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxKey{}, id))
		c.Header(HeaderRequestID, id)
		c.Next()
	}
}

// RequestIDFrom returns the request ID, or "" when ctx has none.
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(ctxKey{}).(string)
	return id
}

// validRequestID accepts 1-64 characters from [A-Za-z0-9._-], so attacker junk never reaches the logs.
func validRequestID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		switch b := id[i]; {
		case 'a' <= b && b <= 'z', 'A' <= b && b <= 'Z', '0' <= b && b <= '9', b == '.', b == '_', b == '-':
		default:
			return false
		}
	}
	return true
}

// AccessLog writes exactly one "request" line per request. The line is written in a defer,
// so it is still written when a panic (http.ErrAbortHandler) unwinds through here.
func AccessLog(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		completed := false
		defer func() {
			status := c.Writer.Status()
			level := slog.LevelInfo
			if status >= http.StatusInternalServerError || !completed {
				level = slog.LevelWarn
			}
			ctx := c.Request.Context()
			logger.LogAttrs(ctx, level, "request",
				slog.String("method", c.Request.Method),
				slog.String("path", c.Request.URL.Path),
				slog.String("route", c.FullPath()), // "" for NoRoute/NoMethod
				slog.Int("status", status),
				slog.Int("bytes", max(c.Writer.Size(), 0)), // Size() is -1 when nothing was written
				slog.Duration("duration", time.Since(start)),
				slog.String("request_id", RequestIDFrom(ctx)),
				slog.Bool("completed", completed),
			)
		}()
		c.Next()
		completed = true // still false here means a panic escaped Recovery (aborted connection)
	}
}

// Recovery turns a panic into the JSON 500 envelope. If the response has already started,
// it aborts the connection instead, so a half-written body never looks complete.
func Recovery(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v) // net/http's deliberate "abort this connection" signal: not a bug
			}
			ctx := c.Request.Context()
			logger.ErrorContext(ctx, "panic",
				"panic", v,
				"request_id", RequestIDFrom(ctx),
				"stack", string(debug.Stack()),
			)
			if c.Writer.Written() {
				panic(http.ErrAbortHandler)
			}
			WriteError(c, errInternal)
		}()
		c.Next()
	}
}

// MaxBody limits the request body to n bytes. Reading past it returns *http.MaxBytesError.
func MaxBody(n int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, n)
		c.Next()
	}
}
