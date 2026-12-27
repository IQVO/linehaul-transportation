package repocontract

import (
	"context"
	"reflect"
	"testing"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/container"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
)

// The station and departure of the loaded-container case.
const (
	stationA = "ds-a"
	route1   = "dep-1"
	loadOne  = "load-1"
)

var containerCases = []named{
	{"a container round-trips and a miss is ErrNotFound", containerRoundTrip},
	{"a stale or duplicate save is ErrConcurrentUpdate", containerConcurrency},
	{"a package is in one active container", containerOnePerPackage},
	{"a container write rolls back with its unit of work", containerRollback},
	{"a loaded container holds no package and round-trips on its load", containerLoadedOnALoad},
}

func newContainer(t *testing.T, id container.ID, packages ...string) *container.Container {
	t.Helper()
	sn := container.Snapshot{ID: id, NodeID: nodeSC, Kind: container.KindCage, StationNodeID: stationA, State: container.StateOpen, Version: 1, TrackingNumbers: packages}
	c, err := container.Restore(sn)
	noErr(t, err)
	return c
}

func containerRoundTrip(t *testing.T, f Fixture) {
	ctx := context.Background()
	_, err := f.Containers.Get(ctx, "container-1")
	wantErr(t, err, ports.ErrNotFound)
	_, err = f.Containers.FindActiveByTracking(ctx, "TN-B")
	wantErr(t, err, ports.ErrNotFound)
	noErr(t, f.Containers.Save(ctx, newContainer(t, "container-1")))
	c, err := f.Containers.Get(ctx, "container-1")
	noErr(t, err)
	for _, tn := range []string{"TN-B", "TN-A"} {
		_, err = c.AddPackage(tn, false, false)
		noErr(t, err)
		noErr(t, f.Containers.Save(ctx, c))
	}
	_, err = c.Close(at)
	noErr(t, err)
	noErr(t, f.Containers.Save(ctx, c))
	got, err := f.Containers.Get(ctx, "container-1")
	noErr(t, err)
	if !reflect.DeepEqual(got.Snapshot(), c.Snapshot()) {
		t.Fatalf("container = %+v, want %+v", got.Snapshot(), c.Snapshot())
	}
	id, err := f.Containers.FindActiveByTracking(ctx, "TN-A")
	noErr(t, err)
	if id != "container-1" {
		t.Fatalf("holder = %s", id)
	}
}

func containerConcurrency(t *testing.T, f Fixture) {
	ctx := context.Background()
	noErr(t, f.Containers.Save(ctx, newContainer(t, "container-1")))
	wantErr(t, f.Containers.Save(ctx, newContainer(t, "container-1")), ports.ErrConcurrentUpdate)
	first, err := f.Containers.Get(ctx, "container-1")
	noErr(t, err)
	stale, err := f.Containers.Get(ctx, "container-1")
	noErr(t, err)
	_, err = first.AddPackage("TN-1", false, false)
	noErr(t, err)
	noErr(t, f.Containers.Save(ctx, first))
	_, err = stale.AddPackage("TN-2", false, false)
	noErr(t, err)
	wantErr(t, f.Containers.Save(ctx, stale), ports.ErrConcurrentUpdate)
}

func containerOnePerPackage(t *testing.T, f Fixture) {
	ctx := context.Background()
	noErr(t, f.Containers.Save(ctx, newContainer(t, "container-1", "TN-1")))
	wantErr(t, f.Containers.Save(ctx, newContainer(t, "container-2", "TN-1")), container.ErrPackageAlreadyContained)
}

func containerRollback(t *testing.T, f Fixture) {
	ctx := context.Background()
	err := f.UoW.Do(ctx, func(ctx context.Context) error {
		noErr(t, f.Containers.Save(ctx, newContainer(t, "container-1", "TN-1")))
		return errBoom
	})
	wantErr(t, err, errBoom)
	_, err = f.Containers.Get(ctx, "container-1")
	wantErr(t, err, ports.ErrNotFound)
}

func containerLoadedOnALoad(t *testing.T, f Fixture) {
	ctx := context.Background()
	c := newContainer(t, "container-1", "TN-A", "TN-B")
	noErr(t, f.Containers.Save(ctx, c))
	_, err := c.Close(at)
	noErr(t, err)
	noErr(t, f.Containers.Save(ctx, c))
	l := saveLoadOn(t, f, "dep-1", "load-1", "TN-0")
	_, err = l.AddContainer("container-1", c.TrackingNumbers(), false, departure.StateScheduled)
	noErr(t, err)
	noErr(t, f.Loads.Save(ctx, l))
	_, err = c.MarkLoaded(container.Route{LoadID: loadOne, DepartureID: route1, OriginNodeID: nodeSC, DestinationNodeID: stationA}, at)
	noErr(t, err)
	noErr(t, f.Containers.Save(ctx, c))
	// A later save of the load keeps its containers.
	_, err = l.AddPackage("TN-C", false, departure.StateScheduled)
	noErr(t, err)
	noErr(t, f.Loads.Save(ctx, l))

	gotLoad, err := f.Loads.Get(ctx, "load-1")
	noErr(t, err)
	if !reflect.DeepEqual(gotLoad.Snapshot(), l.Snapshot()) {
		t.Fatalf("load = %+v, want %+v", gotLoad.Snapshot(), l.Snapshot())
	}
	got, err := f.Containers.Get(ctx, "container-1")
	noErr(t, err)
	if !reflect.DeepEqual(got.Snapshot(), c.Snapshot()) {
		t.Fatalf("container = %+v, want %+v", got.Snapshot(), c.Snapshot())
	}
	_, err = f.Containers.FindActiveByTracking(ctx, "TN-A")
	wantErr(t, err, ports.ErrNotFound)
	noErr(t, f.Containers.Save(ctx, newContainer(t, "container-2", "TN-A")))
}
