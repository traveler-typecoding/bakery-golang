package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/access"
	"bakery-golang/internal/auth"
	"bakery-golang/internal/config"
	"bakery-golang/internal/database"
	"bakery-golang/internal/inventory"
	"bakery-golang/internal/org"
	"bakery-golang/internal/requestid"
	"bakery-golang/internal/sales"
	"bakery-golang/internal/server"
)

func main() {
	// Text logs to stdout; lines logged with a request context get request_id.
	slog.SetDefault(slog.New(requestid.NewLogHandler(slog.NewTextHandler(os.Stdout, nil))))

	if err := run(); err != nil {
		slog.Error("backend stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.Env == config.EnvProduction {
		gin.SetMode(gin.ReleaseMode)
	}

	// Stop on Ctrl+C or `docker stop` (SIGTERM).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	tokens := auth.NewTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL)
	authRepo := auth.NewRepository(db)
	authService := auth.NewService(authRepo, tokens, cfg.RefreshTokenTTL)
	accessService := access.NewService(access.NewRepository(db), authRepo)

	router, err := server.NewRouter(server.Deps{
		Config:    cfg,
		DB:        db,
		Auth:      authService,
		Tokens:    tokens,
		Access:    accessService,
		Org:       org.NewService(org.NewRepository(db)),
		Inventory: inventory.NewService(inventory.NewRepository(db)),
		Sales:     sales.NewService(sales.NewRepository(db)),
	})
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.Info("backend listening", "addr", srv.Addr, "env", cfg.Env)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
