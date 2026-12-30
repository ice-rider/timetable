// Command server runs the timetable HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/api"
	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	authCfg, warnings, err := auth.ConfigFromEnv(os.Getenv)
	if err != nil {
		return fmt.Errorf("auth config: %w", err)
	}
	for _, w := range warnings {
		logger.Warn(w)
	}

	var st *store.Store
	if dbURL := os.Getenv("DATABASE_URL"); dbURL != "" {
		st, err = store.Open(ctx, dbURL)
		if err != nil {
			return err
		}
		defer st.Close()
		if err := st.Migrate(ctx); err != nil {
			return err
		}
		logger.Info("database migrated")
	} else {
		logger.Warn("DATABASE_URL is not set, running without a database")
	}

	authSvc := auth.NewService(st, authCfg, logger)
	if err := authSvc.Bootstrap(ctx); err != nil {
		return err
	}

	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	mcpAddr := os.Getenv("MCP_HTTP_ADDR")
	origins, err := mcpListenerConfig(mcpAddr, os.Getenv("MCP_ALLOW_CONTAINER_BIND") == "true", os.Getenv("MCP_ALLOWED_ORIGINS"))
	if err != nil {
		return err
	}
	web, mcp, err := api.NewApplication(api.Deps{
		Store: st, Auth: authSvc, Logger: logger, AllowDemoSeed: os.Getenv("APP_ENV") == "dev",
	}, mcpAddr != "", origins)
	if err != nil {
		return err
	}
	servers := []*http.Server{{Addr: addr, Handler: web, ReadHeaderTimeout: 10 * time.Second}}
	if mcp != nil {
		servers = append(servers, &http.Server{
			Addr: mcpAddr, Handler: mcp, ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout: 15 * time.Second, WriteTimeout: 135 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
		})
	}
	// Acquire both sockets before serving either handler. This also guarantees
	// that a conflict between API/MCP ports cannot silently disable one.
	listeners := make([]net.Listener, 0, len(servers))
	var listenConfig net.ListenConfig
	for _, server := range servers {
		ln, err := listenConfig.Listen(ctx, "tcp", server.Addr)
		if err != nil {
			for _, opened := range listeners {
				_ = opened.Close()
			}
			return err
		}
		listeners = append(listeners, ln)
	}
	errCh := make(chan error, len(servers))
	for i, server := range servers {
		ln := listeners[i]
		go func() {
			logger.Info("listening", "addr", ln.Addr().String())
			errCh <- server.Serve(ln)
		}()
	}
	var serveErr error
	select {
	case serveErr = <-errCh:
		if errors.Is(serveErr, http.ErrServerClosed) {
			serveErr = nil
		}
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	logger.Info("shutting down")
	for _, server := range servers {
		serveErr = errors.Join(serveErr, server.Shutdown(shutdownCtx))
	}
	return serveErr
}

func mcpListenerConfig(addr string, containerBind bool, allowed string) ([]string, error) {
	if addr == "" {
		return nil, nil
	}
	host, port, err := net.SplitHostPort(addr)
	allowedBind := net.ParseIP(host).IsLoopback() || containerBind && addr == "0.0.0.0:8081"
	if err != nil || port == "" || !allowedBind {
		return nil, errors.New("MCP_HTTP_ADDR must be a numeric loopback address, e.g. 127.0.0.1:8081; use the local Docker Compose override for containers")
	}
	var origins []string
	for _, raw := range strings.Split(allowed, ",") {
		origin := strings.TrimSpace(raw)
		if origin == "" {
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
			u.ForceQuery || (u.Scheme != "http" && u.Scheme != "https") ||
			(u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback()) {
			return nil, errors.New("MCP_ALLOWED_ORIGINS accepts only exact local HTTP(S) origins")
		}
		origins = append(origins, origin)
	}
	return origins, nil
}
