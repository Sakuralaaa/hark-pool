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

	"hark-pool/internal/api"
	"hark-pool/internal/auth"
	"hark-pool/internal/browserlogin"
	"hark-pool/internal/config"
	"hark-pool/internal/crypto"
	"hark-pool/internal/db"
	"hark-pool/internal/mcpserver"
	"hark-pool/internal/scheduler"
	"hark-pool/internal/service"
	"hark-pool/web"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := config.Load()

	keys, err := crypto.LoadOrCreate(cfg.KeyPath())
	if err != nil {
		logger.Error("failed to initialize master encryption key", "err", err)
		os.Exit(1)
	}

	store, err := db.Open(cfg.DBPath())
	if err != nil {
		logger.Error("failed to open sqlite database", "err", err)
		os.Exit(1)
	}
	defer store.Close()

	fileSvc, err := service.NewFileService(store, keys, cfg.FilesDir())
	if err != nil {
		logger.Error("failed to initialize file service", "err", err)
		os.Exit(1)
	}

	authMgr := auth.NewManager(store)
	poolSvc := service.NewPoolService(store, keys, logger)
	projSvc := service.NewProjectService(store, poolSvc, logger)
	sched := scheduler.New(store, poolSvc, projSvc, fileSvc, logger)
	browserMgr := browserlogin.NewManager(store, poolSvc, logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	sched.Start(ctx)

	mcpSrv := mcpserver.New(store, authMgr, poolSvc, projSvc, fileSvc, sched, logger)
	restHandler := api.NewRESTHandler(store, authMgr, poolSvc, projSvc, fileSvc, sched)
	panelHandler := api.NewPanelHandler(store, authMgr, poolSvc, projSvc, fileSvc, sched, browserMgr)
	router := api.NewRouter(mcpSrv, restHandler, panelHandler, web.FS())

	httpSrv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           router,
		ReadHeaderTimeout: 15 * time.Second,
		WriteTimeout:      180 * time.Second, // Allow 120s long-polling on wait_task + streaming keepalives
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		logger.Info("hark-pool listening",
			"addr", cfg.Addr(),
			"data_dir", cfg.DataDir,
			"panel", "http://"+cfg.Addr()+"/panel/",
			"mcp", "http://"+cfg.Addr()+"/mcp",
			"api", "http://"+cfg.Addr()+"/api",
		)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server error", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down gracefully...")

	shutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	browserMgr.Stop()
	_ = httpSrv.Shutdown(shutCtx)
	sched.Stop()
	logger.Info("shutdown complete")
}
