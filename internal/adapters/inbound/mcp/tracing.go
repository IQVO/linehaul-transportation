package mcp

import (
	"context"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

const tracerName = "github.com/claudioed/linehaul-transportation/internal/adapters/inbound/mcp"

// toolNames bounds the span name: the tool name is chosen by the client.
var toolNames = []string{"list_departures", "get_departure"}

// traceToolCalls runs every tools/call, including one the SDK refuses, inside
// an "mcp.tool <name>" span. Error text is never recorded: it quotes input.
func traceToolCalls(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		params, ok := req.GetParams().(*mcp.CallToolParamsRaw)
		if !ok {
			return next(ctx, method, req)
		}
		name := "unknown"
		if slices.Contains(toolNames, params.Name) {
			name = params.Name
		}
		ctx, span := otel.Tracer(tracerName).Start(ctx, "mcp.tool "+name)
		defer span.End()
		span.SetAttributes(attribute.String("mcp.tool", name))

		res, err := next(ctx, method, req)
		if result, isResult := res.(*mcp.CallToolResult); err != nil || (isResult && result != nil && result.IsError) {
			span.SetStatus(codes.Error, "tool call failed")
		}
		return res, err
	}
}
