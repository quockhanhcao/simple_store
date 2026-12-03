package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/quockhanhcao/simple_store/internal/httpx"
)

func NewSessionManager(logger *slog.Logger, store scs.Store) *scs.SessionManager {
	sm := scs.New()
	sm.Store = store
	sm.IdleTimeout = 30 * time.Minute
	sm.Lifetime = 365 * 24 * time.Hour
	sm.Cookie.HttpOnly = true
	sm.Cookie.Persist = false
	sm.Cookie.SameSite = http.SameSiteLaxMode
	sm.Cookie.Path = "/"
	sm.ErrorFunc = func(w http.ResponseWriter, r *http.Request, err error) {
		httpx.Error(w, r, logger, fmt.Errorf("session: %w", err))
	}
	return sm
}
