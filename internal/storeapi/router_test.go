package storeapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/quockhanhcao/simple_store/internal/config"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

func TestRouter(t *testing.T) {
	t.Parallel()
	dev := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), &config.Config{Env: "Development"}, Deps{Catalog: &fakeCatalog{}})
	prod := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), &config.Config{Env: "Production"}, Deps{Catalog: &fakeCatalog{}})

	tests := []struct {
		name         string
		h            http.Handler
		method, path string
		wantStatus   int
		wantInBody   string
	}{
		{"alive in dev", dev, http.MethodGet, "/alive", 200, "Healthy"},
		{"alive is dev only (falls through to the file server)", prod, http.MethodGet, "/alive", 404, "404 page not found"},
		{"wrong method on alive", dev, http.MethodPost, "/alive", 405, `"method_not_allowed"`},
		{"unknown api path", dev, http.MethodGet, "/api/v1/nope", 404, `"not_found"`},
		{"non-GET outside api", dev, http.MethodDelete, "/whatever", 404, `"not_found"`},
		{"frontend index", dev, http.MethodGet, "/", 200, "<!doctype html>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			tt.h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			if rec.Code != tt.wantStatus || !strings.Contains(rec.Body.String(), tt.wantInBody) {
				t.Errorf("%s %s = %d %q, want %d containing %q", tt.method, tt.path, rec.Code, rec.Body, tt.wantStatus, tt.wantInBody)
			}
			if rec.Header().Get("X-Request-ID") == "" {
				t.Error("no X-Request-ID header")
			}
		})
	}
}
