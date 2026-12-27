package telemetry_test

import (
	"context"
	"maps"
	"testing"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/telemetry"
)

func TestSortMetricsCounts(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	previous := otel.GetMeterProvider()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(previous) })

	m, err := telemetry.NewSortMetrics()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	m.Misrouted(ctx, "container")
	m.PackagesLoaded(ctx, "container", 3)
	m.PackagesLoaded(ctx, "direct", 1)
	m.UnknownDestination(ctx)
	m.UnknownDestination(ctx)

	var collected metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &collected); err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, scope := range collected.ScopeMetrics {
		for _, mt := range scope.Metrics {
			sum, ok := mt.Data.(metricdata.Sum[int64])
			if !ok || mt.Unit == "" || mt.Description == "" {
				t.Fatalf("instrument %+v", mt)
			}
			for _, p := range sum.DataPoints {
				via, _ := p.Attributes.Value("via")
				got[mt.Name+"/"+via.AsString()] = p.Value
			}
		}
	}
	want := map[string]int64{
		"linehaul.misroutes/container": 1, "linehaul.packages.loaded/container": 3,
		"linehaul.packages.loaded/direct": 1, "linehaul.packages.unknown_destination/": 2,
	}
	if !maps.Equal(got, want) {
		t.Fatalf("points = %v, want %v", got, want)
	}
}
