//go:build integration

package postgres_test

import (
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/postgres"
	"github.com/claudioed/linehaul-transportation/internal/testing/pgtest"
)

func TestPoolTracesStatementsWithoutArgumentValues(t *testing.T) {
	previous := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)

	pool, err := postgres.NewPool(t.Context(), pgtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	ctx, parent := provider.Tracer("test").Start(t.Context(), "parent")
	var got string
	if err := pool.QueryRow(ctx, "SELECT $1::text", "secret-argument").Scan(&got); err != nil {
		t.Fatal(err)
	}
	parent.End()

	queried := false
	for _, s := range recorder.Ended() {
		queried = queried || strings.Contains(s.Name(), "SELECT")
		for _, a := range s.Attributes() {
			if strings.Contains(a.Value.String(), "secret-argument") {
				t.Errorf("span %q carries an argument value in %s", s.Name(), a.Key)
			}
		}
	}
	if !queried {
		t.Fatalf("no query span among %d spans", len(recorder.Ended()))
	}
}
