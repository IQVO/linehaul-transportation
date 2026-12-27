package sortplan_test

import (
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

func TestEntryForFindsTheStation(t *testing.T) {
	p, _, err := sortplan.Publish("sc-1", "2026-10-23", []sortplan.Entry{
		{StationNodeID: "ds-1", DepartureID: "dep-1", SortPosition: "A"},
		{StationNodeID: "ds-2", DepartureID: "dep-2", SortPosition: "B"},
	}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := p.EntryFor("ds-2"); !ok || e.DepartureID != "dep-2" {
		t.Fatalf("EntryFor = %+v, %v", e, ok)
	}
	if e, ok := p.EntryFor("ds-3"); ok || e != (sortplan.Entry{}) {
		t.Fatalf("unknown station = %+v, %v", e, ok)
	}
}
