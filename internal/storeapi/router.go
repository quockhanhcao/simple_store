package storeapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/alexedwards/scs/v2"
	"github.com/gin-gonic/gin"
	"github.com/quockhanhcao/simple_store/internal/catalog"
	"github.com/quockhanhcao/simple_store/internal/config"
	"github.com/quockhanhcao/simple_store/internal/httpx"
	"github.com/quockhanhcao/simple_store/web"
)

// Deps is everything the router needs from outside; cmd/store builds it. All fields are required.
type Deps struct {
	Catalog  catalogService
	Cart     cartService
	Sessions *scs.SessionManager // from NewSessionManager
}

func NewRouter(logger *slog.Logger, cfg *config.Config, deps Deps) http.Handler {
	r := gin.New()
	r.HandleMethodNotAllowed = true
	r.ContextWithFallback = true
	_ = r.SetTrustedProxies(nil)

	r.Use(
		httpx.RequestID(),
		httpx.AccessLog(logger),
		httpx.Recovery(logger),
		httpx.ErrorHandler(logger, mapError),
	)

	// method not allowed or not defined routes
	r.NoMethod(func(c *gin.Context) {
		httpx.Abort(c, httpx.ErrMethodNotAllowed)
	})
	r.NoRoute(noRoute(http.FileServerFS(web.Store())))

	if cfg.IsDevelopment() {
		r.GET("/alive", func(c *gin.Context) {
			c.String(http.StatusOK, "Healthy")
		})
	}

	api := r.Group("/api/v1", httpx.MaxBody(1<<20)) // 1 MB request bodies
	(&catalogHandler{svc: deps.Catalog}).register(api)
	(&cartHandler{svc: deps.Cart, sessions: deps.Sessions}).register(api)

	// scs wraps the whole engine: it loads the session before gin runs and writes the
	// cookie when the response starts, but only if a handler changed the session.
	return deps.Sessions.LoadAndSave(r)
}

// mapError turns service sentinels into responses. Anything it doesn't know is a 500.
func mapError(err error) *httpx.APIError {
	switch {
	case errors.Is(err, catalog.ErrProductNotFound):
		return httpx.ErrNotFound
	}
	return nil
}

func noRoute(static http.Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") || (c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead) {
			httpx.Abort(c, httpx.ErrNotFound)
			return
		}
		static.ServeHTTP(c.Writer, c.Request)
	}
}
