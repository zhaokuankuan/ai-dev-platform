package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ai-dev-platform/server/internal/app"
	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/store"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "path to config yaml file")
	addrFlag := flag.String("addr", "", "override listen address, e.g. :8080")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("load config failed: %v", err)
	}
	if *addrFlag != "" {
		cfg.Server.Addr = *addrFlag
	}

	db, err := store.Open(cfg)
	if err != nil {
		log.Fatalf("open database failed: %v", err)
	}
	if err := store.Seed(db, cfg); err != nil {
		log.Fatalf("seed database failed: %v", err)
	}

	srv := app.NewServer(cfg, db)
	httpSrv := &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           srv.Engine,
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		displayAddr := cfg.Server.Addr
		if len(displayAddr) > 0 && displayAddr[0] == ':' {
			displayAddr = "localhost" + displayAddr
		}
		fmt.Printf("\n======================================================\n")
		fmt.Printf("  %s (%s)\n", cfg.Server.PlatformName, config.BuildVersion)
		fmt.Printf("  Listen  : http://%s\n", displayAddr)
		fmt.Printf("  Database: %s (%s)\n", cfg.Database.Driver, cfg.Database.DSN)
		fmt.Printf("  Admin   : admin / admin123\n")
		fmt.Printf("======================================================\n\n")
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server listen failed: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
