package main

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/claudioed/linehaul-transportation/internal/adapters/httpobs"
)

// newRouter wraps the MCP handler in a small chi router so the binary is
// deployable behind Kubernetes probes:
//
//   - GET /healthz  -> 200 {"status":"ok"} (open; liveness/readiness probes).
//   - /  and /mcp   -> the MCP Streamable HTTP handler. Both paths are served
//     so an agent endpoint convention of ".../mcp" and a root-mounted
//     endpoint both work.
//
// The middleware order is the fleet observability standard, identical to the
// REST router: RequestID, otelchi, the request-duration histogram,
// RequestLogger, Recoverer. telemetry.Setup must have run before this call.
//
// No auth middleware is ever added here (TestNoAuthMiddlewareReintroduced in
// internal/architecture).
func newRouter(mcpHandler http.Handler, logger *slog.Logger, serviceName string) http.Handler {
	r := chi.NewRouter()
	httpobs.UseObservability(r, serviceName, logger)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	r.Mount("/mcp", mcpHandler)
	r.Mount("/", mcpHandler)
	return r
}
