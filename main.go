package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

//go:embed web
var embeddedWeb embed.FS

type config struct {
	addr          string
	databasePath  string
	adminUsername string
	adminPassword string
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func loadConfig() (config, error) {
	var cfg config
	flag.StringVar(&cfg.addr, "addr", envOr("ADDR", "127.0.0.1:8080"), "HTTP listen address")
	flag.StringVar(&cfg.databasePath, "db", envOr("DB", envOr("DB_PATH", envOr("DATABASE_PATH", "stroodle.db"))), "SQLite database path")
	cfg.adminUsername = "admin"
	cfg.adminPassword = os.Getenv("ADMIN_PASSWORD")
	flag.Parse()
	if cfg.adminPassword == "" {
		return config{}, errors.New("admin password is required (set ADMIN_PASSWORD)")
	}
	if len(cfg.adminPassword) > maxCredentialBytes {
		return config{}, errors.New("admin password must be at most 1024 bytes")
	}
	if cfg.addr == "" || cfg.databasePath == "" {
		return config{}, errors.New("listen address and database path must not be empty")
	}
	return cfg, nil
}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}

	store, err := openStore(cfg.databasePath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer store.close()

	webRoot, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		log.Fatalf("load embedded web files: %v", err)
	}
	handler := newServer(store, webRoot, cfg.adminUsername, cfg.adminPassword)

	server := &http.Server{
		Addr:              cfg.addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		<-stop.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("HTTP shutdown: %v", err)
		}
	}()

	log.Printf("stroodle listening on %s", cfg.addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(fmt.Errorf("serve: %w", err))
	}
}
