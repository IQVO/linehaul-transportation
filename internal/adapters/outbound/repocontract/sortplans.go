package repocontract

import (
	"context"
	"reflect"
	"testing"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

var sortPlanCases = []named{
	{"a plan round-trips, is replaced and a miss is ErrNotFound", sortPlanRoundTrip},
	{"a stale or duplicate save is ErrConcurrentUpdate", sortPlanConcurrency},
	{"a write rolls back with its unit of work", sortPlanRollback},
}

func newSortPlan(t *testing.T) *sortplan.Plan {
	t.Helper()
	p, _, err := sortplan.Publish(nodeSC, "2026-10-23", []sortplan.Entry{
		{StationNodeID: "ds-b", DepartureID: depA, SortPosition: "B-2"},
		{StationNodeID: stationA, DepartureID: depA, SortPosition: "A-1"},
	}, at)
	noErr(t, err)
	return p
}

func sortPlanRoundTrip(t *testing.T, f Fixture) {
	ctx := context.Background()
	_, err := f.SortPlans.Get(ctx, nodeSC, "2026-10-23")
	wantErr(t, err, ports.ErrNotFound)
	p := newSortPlan(t)
	noErr(t, f.SortPlans.Save(ctx, p))
	got, err := f.SortPlans.Get(ctx, nodeSC, "2026-10-23")
	noErr(t, err)
	if !reflect.DeepEqual(got.Snapshot(), p.Snapshot()) {
		t.Fatalf("plan = %+v, want %+v", got.Snapshot(), p.Snapshot())
	}
	_, err = got.Replace([]sortplan.Entry{{StationNodeID: "ds-3", DepartureID: depA, SortPosition: "C"}}, at)
	noErr(t, err)
	noErr(t, f.SortPlans.Save(ctx, got))
	again, err := f.SortPlans.Get(ctx, nodeSC, "2026-10-23")
	noErr(t, err)
	if !reflect.DeepEqual(again.Snapshot(), got.Snapshot()) {
		t.Fatalf("replaced plan = %+v", again.Snapshot())
	}
	_, err = f.SortPlans.Get(ctx, nodeSC, "2026-10-24")
	wantErr(t, err, ports.ErrNotFound)
}

func sortPlanConcurrency(t *testing.T, f Fixture) {
	ctx := context.Background()
	noErr(t, f.SortPlans.Save(ctx, newSortPlan(t)))
	wantErr(t, f.SortPlans.Save(ctx, newSortPlan(t)), ports.ErrConcurrentUpdate)
	first, err := f.SortPlans.Get(ctx, nodeSC, "2026-10-23")
	noErr(t, err)
	stale, err := f.SortPlans.Get(ctx, nodeSC, "2026-10-23")
	noErr(t, err)
	_, err = first.Replace([]sortplan.Entry{}, at)
	noErr(t, err)
	noErr(t, f.SortPlans.Save(ctx, first))
	_, err = stale.Replace([]sortplan.Entry{}, at)
	noErr(t, err)
	wantErr(t, f.SortPlans.Save(ctx, stale), ports.ErrConcurrentUpdate)
}

func sortPlanRollback(t *testing.T, f Fixture) {
	ctx := context.Background()
	err := f.UoW.Do(ctx, func(ctx context.Context) error {
		noErr(t, f.SortPlans.Save(ctx, newSortPlan(t)))
		return errBoom
	})
	wantErr(t, err, errBoom)
	_, err = f.SortPlans.Get(ctx, nodeSC, "2026-10-23")
	wantErr(t, err, ports.ErrNotFound)
}
