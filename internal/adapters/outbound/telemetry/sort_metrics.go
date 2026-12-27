package telemetry

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
)

// The sort-centre instruments (ADR 0021).
const (
	misroutesName          = "linehaul.misroutes"
	packagesLoadedName     = "linehaul.packages.loaded"
	unknownDestinationName = "linehaul.packages.unknown_destination"

	viaKey = attribute.Key("via")
)

// SortMetrics implements ports.SortMetrics against the global MeterProvider.
type SortMetrics struct {
	misroutes, loaded, unknown metric.Int64Counter
}

var _ ports.SortMetrics = (*SortMetrics)(nil)

// NewSortMetrics registers the counters. Call it after Setup.
func NewSortMetrics() (*SortMetrics, error) {
	meter := otel.Meter(meterName)
	misroutes, err := meter.Int64Counter(misroutesName, metric.WithUnit("{scan}"),
		metric.WithDescription("Scans refused as a misroute, by via (container or direct)."))
	if err != nil {
		return nil, err
	}
	loaded, err := meter.Int64Counter(packagesLoadedName, metric.WithUnit("{package}"),
		metric.WithDescription("Packages put onto a load, by via (container or direct)."))
	if err != nil {
		return nil, err
	}
	unknown, err := meter.Int64Counter(unknownDestinationName, metric.WithUnit("{package}"),
		metric.WithDescription("Scans accepted without a misroute check because the delivery station of the package is unknown."))
	if err != nil {
		return nil, err
	}
	return &SortMetrics{misroutes: misroutes, loaded: loaded, unknown: unknown}, nil
}

// Misrouted counts a refused scan.
func (m *SortMetrics) Misrouted(ctx context.Context, via string) {
	m.misroutes.Add(ctx, 1, metric.WithAttributes(viaKey.String(via)))
}

// PackagesLoaded counts packages put onto a load.
func (m *SortMetrics) PackagesLoaded(ctx context.Context, via string, n int) {
	m.loaded.Add(ctx, int64(n), metric.WithAttributes(viaKey.String(via)))
}

// UnknownDestination counts a package accepted unchecked.
func (m *SortMetrics) UnknownDestination(ctx context.Context) { m.unknown.Add(ctx, 1) }
