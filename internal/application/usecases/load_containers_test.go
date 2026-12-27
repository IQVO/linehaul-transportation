package usecases_test

import (
	"strings"
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/container"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/load"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// loadWorld is cageFilled with a second package, the cage closed and a load
// open on dep-1 (load-1) and on dep-2 (load-2).
func loadWorld(e *env) {
	cageFilled(e)
	_, err := e.svc.AddPackageToContainer(e.ctx, "container-1", "TN2")
	e.must(err)
	_, err = e.svc.CloseContainer(e.ctx, "container-1")
	e.must(err)
	for _, dep := range []string{"dep-1", "dep-2"} {
		_, err := e.svc.OpenLoad(e.ctx, dep)
		e.must(err)
	}
}

// otherRoute saves dep-3, from origin to a sort center, with a load on it.
func otherRoute(e *env, origin string) string {
	d, _, err := departure.Schedule(departure.Spec{
		ID: "dep-3", LaneID: "lane-3", Kind: departure.KindLinehaul, OriginNodeID: origin, DestinationNodeID: "n-sc9",
		OriginType: network.SortationCenter, DestinationType: network.SortationCenter,
		CutoffAt: t0.Add(time.Hour), DepartsAt: t0.Add(time.Hour), ArrivesAt: t0.Add(2 * time.Hour), CapacityPackages: 5,
	}, true, t0)
	e.must(err)
	e.must(e.store.Departures().Save(e.ctx, d))
	l, err := e.svc.OpenLoad(e.ctx, "dep-3")
	e.must(err)
	return l.LoadID
}

func TestLoadContainerLoadsAllAtOnceAndRepeatsAsANoOp(t *testing.T) {
	e := newEnv(t)
	loadWorld(e)
	before := len(e.outbox.Events())
	v, err := e.svc.LoadContainer(e.ctx, "load-1", "container-1")
	e.must(err)
	if strings.Join(v.TrackingNumbers, ",") != "TN1,TN2" || strings.Join(v.ContainerIDs, ",") != "container-1" || v.PackageCount != 2 {
		t.Fatalf("load = %+v", v)
	}
	sameNames(t, e.eventNames()[before:], []string{"ContainerLoaded", "DepartureCapacityChanged"})
	ev := eventsOf[container.ContainerLoaded](e)[0]
	want := container.ContainerLoaded{Header: ev.Header, ContainerID: "container-1", LoadID: "load-1", DepartureID: "dep-1", NodeID: "n-sc", StationNodeID: "n-ds", PackageCount: 2, LoadedAt: t0}
	if ev != want || e.departure("dep-1").Booked() != 2 {
		t.Fatalf("event = %+v, booked %d", ev, e.departure("dep-1").Booked())
	}
	counts := e.store.Counts()
	again, err := e.svc.LoadContainer(e.ctx, "load-1", "container-1")
	e.must(err)
	e.unchanged(counts)
	if again.PackageCount != 2 {
		t.Fatalf("again = %+v", again)
	}
	_, err = e.svc.LoadContainer(e.ctx, "load-2", "container-1")
	wantErr(t, "loaded elsewhere", err, shared.ErrIllegalTransition)
	// A loaded package is no longer contained: it is on the load.
	_, err = e.svc.AddPackage(e.ctx, "load-2", "TN1")
	wantErr(t, "on a load", err, load.ErrPackageAlreadyLoaded)
}

func TestLoadContainerFollowsTheSortPlan(t *testing.T) {
	e := newEnv(t)
	loadWorld(e)
	// dep-3 ends elsewhere; the plan of today names it for the station.
	id := otherRoute(e, "n-sc")
	_, err := e.svc.LoadContainer(e.ctx, id, "container-1")
	wantErr(t, "plan names dep-1", err, container.ErrDestinationMismatch)
	e.must(publishPlan(e, "dep-3"))
	v, err := e.svc.LoadContainer(e.ctx, id, "container-1")
	e.must(err)
	if v.PackageCount != 2 {
		t.Fatalf("load = %+v", v)
	}
}

func TestLoadContainerRefusalsChangeNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		arrange func(e *env) (loadID, containerID string)
		want    error
	}{
		"unknown load":      {func(*env) (string, string) { return "nope", "container-1" }, ports.ErrNotFound},
		"unknown container": {func(*env) (string, string) { return "load-1", "nope" }, ports.ErrNotFound},
		"open container": {func(e *env) (string, string) {
			c, err := openCage(e)
			e.must(err)
			return "load-1", c.ContainerID
		}, shared.ErrIllegalTransition},
		"other node": {func(e *env) (string, string) { return otherRoute(e, "n-else"), "container-1" }, container.ErrDestinationMismatch},
		"no plan and another destination": {func(e *env) (string, string) {
			id := otherRoute(e, "n-sc")
			e.clock.Set(t0)
			e.must(publishPlan(e, "dep-1"))
			return id, "container-1"
		}, container.ErrDestinationMismatch},
		"closed load": {func(e *env) (string, string) {
			_, err := e.svc.CloseLoad(e.ctx, "load-1")
			e.must(err)
			return "load-1", "container-1"
		}, shared.ErrIllegalTransition},
		"departure full": {func(e *env) (string, string) {
			e.book("dep-1", 4)
			return "load-1", "container-1"
		}, departure.ErrDepartureFull},
		"past cutoff": {func(e *env) (string, string) {
			e.clock.Set(t0.Add(2 * time.Hour))
			return "load-1", "container-1"
		}, departure.ErrDepartureClosed},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			loadWorld(e)
			loadID, containerID := tc.arrange(e)
			before := e.store.Counts()
			v, err := e.svc.LoadContainer(e.ctx, loadID, containerID)
			wantErr(t, name, err, tc.want)
			e.unchanged(before)
			if v.LoadID != "" {
				t.Fatalf("view = %+v", v)
			}
		})
	}
}
