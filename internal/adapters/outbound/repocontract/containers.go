package repocontract

import (
	"context"
	"reflect"
	"testing"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/container"
)

var containerCases = []named{
	{"a container round-trips and a miss is ErrNotFound", containerRoundTrip},
	{"a stale or duplicate save is ErrConcurrentUpdate", containerConcurrency},
	{"a package is in one active container", containerOnePerPackage},
	{"a container write rolls back with its unit of work", containerRollback},
}

func newContainer(t *testing.T, id container.ID, packages ...string) *container.Container {
	t.Helper()
	sn := container.Snapshot{ID: id, NodeID: nodeSC, Kind: container.KindCage, StationNodeID: "ds-a", State: container.StateOpen, Version: 1, TrackingNumbers: packages}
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
