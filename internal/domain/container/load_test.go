package container_test

import (
	"errors"
	"testing"

	"github.com/claudioed/linehaul-transportation/internal/domain/container"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

func closed(t *testing.T) *container.Container {
	t.Helper()
	c := open(t)
	add(t, c, "TN1", true)
	if _, err := c.Close(now); err != nil {
		t.Fatal(err)
	}
	return c
}

var direct = container.Route{LoadID: "load-1", DepartureID: "dep-1", OriginNodeID: "sc-1", DestinationNodeID: "ds-1"}

func TestCheckRoute(t *testing.T) {
	planned := direct
	planned.DestinationNodeID, planned.PlannedDepartureID = "sc-2", "dep-1"
	otherPlan := planned
	otherPlan.PlannedDepartureID = "dep-2"
	noPlan := planned
	noPlan.PlannedDepartureID = ""
	elsewhere := direct
	elsewhere.OriginNodeID = "sc-9"
	for name, tc := range map[string]struct {
		route container.Route
		want  error
	}{
		"ends at the station": {direct, nil},
		"named by the plan":   {planned, nil},
		"plan names another":  {otherPlan, container.ErrDestinationMismatch},
		"no plan":             {noPlan, container.ErrDestinationMismatch},
		"other node":          {elsewhere, container.ErrDestinationMismatch},
	} {
		if err := closed(t).CheckRoute(tc.route); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := open(t).CheckRoute(direct); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Errorf("open: %v", err)
	}
}

func TestMarkLoaded(t *testing.T) {
	c := closed(t)
	bad := direct
	bad.OriginNodeID = "sc-9"
	if evs, err := c.MarkLoaded(bad, now); err == nil || evs != nil || c.State() != container.StateClosed {
		t.Fatalf("refused: %v %v", evs, err)
	}
	evs, err := c.MarkLoaded(direct, now)
	if err != nil || c.State() != container.StateLoaded || c.Version() != 4 || len(evs) != 1 {
		t.Fatalf("loaded: %v %v %+v", evs, err, c.Snapshot())
	}
	assertLoadedEvent(t, evs[0].(container.ContainerLoaded))
	if c.NodeID() != "sc-1" || c.StationNodeID() != "ds-1" || len(c.TrackingNumbers()) != 1 {
		t.Fatalf("accessors: %+v", c.Snapshot())
	}
	assertLoadedIsFinal(t, c)
}

func assertLoadedEvent(t *testing.T, e container.ContainerLoaded) {
	t.Helper()
	want := container.ContainerLoaded{
		Header: shared.Header{Version: 4, At: now.UTC()}, ContainerID: "container-1", LoadID: "load-1", DepartureID: "dep-1",
		NodeID: "sc-1", StationNodeID: "ds-1", PackageCount: 1, LoadedAt: now.UTC(),
	}
	if e != want || e.EventName() != "ContainerLoaded" || e.Entity() != "container" || e.SubjectID() != "container-1" {
		t.Fatalf("event = %+v", e)
	}
}

func assertLoadedIsFinal(t *testing.T, c *container.Container) {
	t.Helper()
	if _, err := c.MarkLoaded(direct, now); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Errorf("twice: %v", err)
	}
	if _, err := c.Close(now); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Errorf("close loaded: %v", err)
	}
	if got, err := container.Restore(c.Snapshot()); err != nil || got.State() != container.StateLoaded {
		t.Errorf("restore: %v", err)
	}
	if container.StateLoaded.Active() || !container.StateOpen.Active() || !container.StateClosed.Active() {
		t.Error("only OPEN and CLOSED are active")
	}
}
