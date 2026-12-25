package mcp_test

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	inboundmcp "github.com/claudioed/linehaul-transportation/internal/adapters/inbound/mcp"
)

func TestEveryToolCallGetsOneSpanWithABoundedName(t *testing.T) {
	previous := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))

	serverSide, clientSide := mcp.NewInMemoryTransports()
	if _, err := inboundmcp.NewServer(inboundmcp.Deps{}).Connect(t.Context(), serverSide, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(t.Context(), clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	// Both calls are refused by the SDK, before any handler runs.
	_, _ = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_departure", Arguments: map[string]any{"nope": 1}})
	_, _ = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "jane@example.test"})

	spans := recorder.Ended()
	if len(spans) != 2 || spans[0].Name() != "mcp.tool get_departure" || spans[1].Name() != "mcp.tool unknown" {
		t.Fatalf("spans = %v", spans)
	}
	for _, s := range spans {
		if s.Status().Code != codes.Error || len(s.Events()) != 0 {
			t.Errorf("span %q status %v events %v", s.Name(), s.Status(), s.Events())
		}
	}
}
