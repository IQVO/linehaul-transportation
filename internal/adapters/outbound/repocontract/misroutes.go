package repocontract

import (
	"context"
	"testing"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/misroute"
)

var misrouteCases = []named{
	{"a misroute round-trips, is written once and a miss is ErrNotFound", misrouteRoundTrip},
	{"a misroute rolls back with its unit of work", misrouteRollback},
}

func misrouteRoundTrip(t *testing.T, f Fixture) {
	ctx := context.Background()
	_, err := f.Misroutes.Get(ctx, "misroute-1")
	wantErr(t, err, ports.ErrNotFound)
	want, _ := misroute.Record("misroute-1", misroute.Scan{
		TrackingNumber: "TN-1", NodeID: nodeSC, StationNodeID: "ds-b", ContainerID: "container-1", ContainerStationNodeID: stationA,
		LoadID: loadOne, DepartureID: route1, DepartureDestinationNodeID: "sc-2", PlannedDepartureID: "dep-2",
	}, at)
	noErr(t, f.Misroutes.Save(ctx, want))
	wantErr(t, f.Misroutes.Save(ctx, want), ports.ErrConcurrentUpdate)
	got, err := f.Misroutes.Get(ctx, "misroute-1")
	noErr(t, err)
	if got != want {
		t.Fatalf("misroute = %+v, want %+v", got, want)
	}
}

func misrouteRollback(t *testing.T, f Fixture) {
	ctx := context.Background()
	err := f.UoW.Do(ctx, func(ctx context.Context) error {
		m, _ := misroute.Record("misroute-1", misroute.Scan{TrackingNumber: "TN-1"}, at)
		noErr(t, f.Misroutes.Save(ctx, m))
		return errBoom
	})
	wantErr(t, err, errBoom)
	_, err = f.Misroutes.Get(ctx, "misroute-1")
	wantErr(t, err, ports.ErrNotFound)
}
