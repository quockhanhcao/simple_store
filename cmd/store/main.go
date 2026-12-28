package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/gin-gonic/gin"
	"github.com/quockhanhcao/simple_store/internal/cart"
	"github.com/quockhanhcao/simple_store/internal/catalog"
	"github.com/quockhanhcao/simple_store/internal/config"
	"github.com/quockhanhcao/simple_store/internal/db"
	sqlcdb "github.com/quockhanhcao/simple_store/internal/db/sqlc"
	"github.com/quockhanhcao/simple_store/internal/identity"
	"github.com/quockhanhcao/simple_store/internal/platform"
	"github.com/quockhanhcao/simple_store/internal/storeapi"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Getenv, os.Stdout)
	stop() // before os.Exit, which skips deferred calls
	if err != nil {
		fmt.Fprintln(os.Stderr, "store:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	logger := platform.NewLogger(stdout, cfg.LogLevel, cfg.LogFormat)
	if !cfg.IsDevelopment() {
		gin.SetMode(gin.ReleaseMode) // global: set once, before building the router
	}

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool, logger); err != nil {
		return err
	}
	if err := db.Seed(ctx, pool, logger, identity.HashPassword, identity.NewSecurityStamp); err != nil {
		return err
	}

	queries := sqlcdb.New(pool)
	catalogSvc := catalog.NewService(queries)
	router := storeapi.NewRouter(logger, cfg, storeapi.Deps{
		Catalog:  catalogSvc,
		Cart:     cart.NewService(catalogSvc),
		Sessions: storeapi.NewSessionManager(nil), // in memory: a restart empties every cart
	})
	return platform.Serve(ctx, logger, cfg.StoreAddr, router)
}
