package usecases_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/misroute"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

type sortCounts struct{ calls []string }

func (c *sortCounts) Misrouted(_ context.Context, via string) {
	c.calls = append(c.calls, "misrouted "+via)
}

func (c *sortCounts) PackagesLoaded(_ context.Context, via string, n int) {
	c.calls = append(c.calls, fmt.Sprintf("loaded %s %d", via, n))
}

func (c *sortCounts) UnknownDestination(context.Context) { c.calls = append(c.calls, "unknown") }

// misrouteWorld has today's plan of n-sc sending n-ds to dep-1 and n-ds2 to
// dep-2, TN-WRONG for n-ds2, TN-RIGHT for n-ds, and a load open on dep-1.
func misrouteWorld(t *testing.T) (*env, *sortCounts) {
	t.Helper()
	counts := &sortCounts{}
	e := newEnv(t, func(d *usecases.Deps) { d.SortMetrics = counts })
	sortWorld(e)
	_, _, err := e.svc.PublishSortPlan(e.ctx, usecases.PublishSortPlanCommand{
		NodeID: "n-sc", Date: "2026-10-23",
		Entries: []sortplan.Entry{
			{StationNodeID: "n-ds", DepartureID: "dep-1", SortPosition: "A"},
			{StationNodeID: "n-ds2", DepartureID: "dep-2", SortPosition: "B"},
		},
	})
	e.must(err)
	e.must(e.store.Destinations().Save(e.ctx, "TN-WRONG", "n-ds2"))
	e.must(e.store.Destinations().Save(e.ctx, "TN-RIGHT", "n-ds"))
	_, err = e.svc.OpenLoad(e.ctx, "dep-1")
	e.must(err)
	return e, counts
}

func wantCalls(t *testing.T, c *sortCounts, want ...string) {
	t.Helper()
	if !slices.Equal(c.calls, want) {
		t.Fatalf("metrics = %v, want %v", c.calls, want)
	}
}

// refusedAndRecorded proves a misroute: nothing changes but the record and its
// event.
func refusedAndRecorded(e *env, scan func() error, want misroute.Scan) {
	e.t.Helper()
	before := e.store.Counts()
	wantErr(e.t, "scan", scan(), misroute.ErrPackageMisrouted)
	before.Misroutes++
	before.OutboxEvents++
	if after := e.store.Counts(); after != before {
		e.t.Fatalf("store = %+v, want %+v", after, before)
	}
	m, err := e.store.Misroutes().Get(e.ctx, "misroute-1")
	e.must(err)
	if m.Scan != want || !m.DetectedAt.Equal(t0) {
		e.t.Fatalf("misroute = %+v, want %+v", m, want)
	}
	if ev := eventsOf[misroute.PackageMisrouted](e); len(ev) != 1 || ev[0].Scan != want || ev[0].MisrouteID != "misroute-1" {
		e.t.Fatalf("events = %+v", ev)
	}
}

func TestAScanIntoTheWrongContainerIsAMisroute(t *testing.T) {
	e, counts := misrouteWorld(t)
	_, err := openCage(e)
	e.must(err)
	refusedAndRecorded(e, func() error {
		v, err := e.svc.AddPackageToContainer(e.ctx, "container-1", "TN-WRONG")
		if v.ContainerID != "" {
			t.Fatalf("view = %+v", v)
		}
		return err
	}, misroute.Scan{TrackingNumber: "TN-WRONG", NodeID: "n-sc", StationNodeID: "n-ds2", ContainerID: "container-1", ContainerStationNodeID: "n-ds"})
	wantCalls(t, counts, "misrouted container")
	for _, tn := range []string{"TN-RIGHT", "TN-RIGHT", "TN-NOBODY"} {
		_, err := e.svc.AddPackageToContainer(e.ctx, "container-1", tn)
		e.must(err)
	}
	wantCalls(t, counts, "misrouted container", "unknown")
}

func TestADirectScanAgainstTheSortPlanIsAMisroute(t *testing.T) {
	e, counts := misrouteWorld(t)
	refusedAndRecorded(e, func() error {
		_, err := e.svc.AddPackage(e.ctx, "load-1", "TN-WRONG")
		return err
	}, misroute.Scan{
		TrackingNumber: "TN-WRONG", NodeID: "n-sc", StationNodeID: "n-ds2", LoadID: "load-1",
		DepartureID: "dep-1", DepartureDestinationNodeID: "n-ds", PlannedDepartureID: "dep-2",
	})
	wantCalls(t, counts, "misrouted direct")
	for _, tn := range []string{"TN-RIGHT", "TN-RIGHT", "TN-NOBODY"} {
		_, err := e.svc.AddPackage(e.ctx, "load-1", tn)
		e.must(err)
	}
	wantCalls(t, counts, "misrouted direct", "loaded direct 1", "loaded direct 1", "unknown")
	if e.departure("dep-1").Booked() != 2 {
		t.Fatalf("booked = %d", e.departure("dep-1").Booked())
	}
}

// Without a plan of the node on the departure's date, or without an entry for
// the station, nothing is refused.
func TestADirectScanWithoutAPlanIsNotChecked(t *testing.T) {
	for name, arrange := range map[string]func(e *env){
		"no plan on that date": func(e *env) {
			n := e.node("n-sc", network.SortationCenter, network.OperatorNetwork, network.StatusActive)
			n.Timezone = "Pacific/Kiritimati" // the departure leaves on another local date
			e.must(e.store.Nodes().Save(e.ctx, n))
		},
		"no time zone": func(e *env) {
			e.must(e.store.Nodes().Save(e.ctx, network.NodeView{ID: "n-sc", Type: network.SortationCenter}))
		},
		"no entry": func(e *env) { e.must(e.store.Destinations().Save(e.ctx, "TN-WRONG", "n-ds9")) },
	} {
		t.Run(name, func(t *testing.T) {
			e, counts := misrouteWorld(t)
			arrange(e)
			_, err := e.svc.AddPackage(e.ctx, "load-1", "TN-WRONG")
			e.must(err)
			wantCalls(t, counts, "loaded direct 1")
		})
	}
	t.Run("unknown node", func(t *testing.T) {
		e := newEnv(t)
		e.departureAt("dep-9", departure.KindLinehaul, time.Hour, 5)
		e.must(e.store.Destinations().Save(e.ctx, "TN-WRONG", "n-ds2"))
		l, err := e.svc.OpenLoad(e.ctx, "dep-9")
		e.must(err)
		_, err = e.svc.AddPackage(e.ctx, l.LoadID, "TN-WRONG")
		e.must(err)
	})
}

type brokenMisroutes struct{ err error }

func (b brokenMisroutes) Get(context.Context, misroute.ID) (misroute.Misroute, error) {
	return misroute.Misroute{}, b.err
}

func (b brokenMisroutes) Save(context.Context, misroute.Misroute) error { return b.err }

func TestAMisrouteThatCannotBeRecordedReturnsThatFailure(t *testing.T) {
	boom := errors.New("boom")
	e, counts := misrouteWorld(t)
	_, err := openCage(e)
	e.must(err)
	e.svc.Misroutes = brokenMisroutes{boom}
	before := e.store.Counts()
	_, err = e.svc.AddPackageToContainer(e.ctx, "container-1", "TN-WRONG")
	wantErr(t, "save", err, boom)
	if errors.Is(err, misroute.ErrPackageMisrouted) {
		t.Fatal("an unrecorded misroute must not answer as one")
	}
	e.unchanged(before)
	wantCalls(t, counts)
}

func TestLoadingAContainerCountsItsPackages(t *testing.T) {
	counts := &sortCounts{}
	e := newEnv(t, func(d *usecases.Deps) { d.SortMetrics = counts })
	loadWorld(e)
	counts.calls = nil
	for range 2 {
		_, err := e.svc.LoadContainer(e.ctx, "load-1", "container-1")
		e.must(err)
	}
	wantCalls(t, counts, "loaded container 2")
}
