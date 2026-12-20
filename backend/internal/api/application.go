package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/mcp"
)

// NewApplication builds the web API and, when explicitly enabled, a separate
// listener handler. Both share the same job manager. The MCP path is never
// installed into the web API, Caddy proxy, or frontend origin.
func NewApplication(d Deps, enableMCP bool, origins []string) (web, agent http.Handler, err error) {
	s := newServer(d)
	if !enableMCP {
		return s.handler(), nil, nil
	}
	if s.store == nil || s.store.Pool() == nil {
		return nil, nil, errors.New("MCP requires the timetable database")
	}
	core, err := mcp.NewHandler(mcp.Config{
		Name: "timetable", Version: "0.2",
		AllowedOrigins: origins,
		Authenticate: func(ctx context.Context, token string) (mcp.Principal, error) {
			p, err := auth.AuthenticateMCP(ctx, s.store, token)
			if err != nil {
				if errors.Is(err, auth.ErrMCPInvalidCredential) {
					return mcp.Principal{}, err
				}
				return mcp.Principal{}, mcp.ErrUnavailable
			}
			return mcp.Principal{UserID: p.UserID, Login: p.Login}, nil
		},
		Tools: s.mcpTools(),
	})
	if err != nil {
		return nil, nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", core)
	return s.handler(), mux, nil
}
