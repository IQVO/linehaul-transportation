package sortplan_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

var now = time.Date(2026, 10, 23, 12, 0, 0, 0, time.FixedZone("x", 3600))

func entry(station, dep string) sortplan.Entry {
	return sortplan.Entry{StationNodeID: station, DepartureID: departure.ID(dep), SortPosition: "A-1"}
}

func entries(n int) []sortplan.Entry {
	out := make([]sortplan.Entry, n)
	for i := range out {
		out[i] = entry("ds-"+strconv.Itoa(i), "dep-1")
	}
	return out
}

func TestValidateKey(t *testing.T) {
	for _, c := range []struct {
		node, date string
		ok         bool
	}{
		{"sc-1", "2026-10-23", true},
		{"", "2026-10-23", false},
		{"sc-1", "", false},
		{"sc-1", "2026-13-01", false},
		{"sc-1", "23/10/2026", false},
	} {
		err := sortplan.ValidateKey(c.node, c.date)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, shared.ErrValidation)) {
			t.Errorf("%q %q: %v", c.node, c.date, err)
		}
	}
}

func TestValidateEntries(t *testing.T) {
	long := entry("ds-1", "dep-1")
	long.SortPosition = strings.Repeat("a", sortplan.MaxSortPosition)
	tooLong := long
	tooLong.SortPosition += "a"
	for name, c := range map[string]struct {
		in []sortplan.Entry
		ok bool
	}{
		"empty":             {nil, true},
		"at the limit":      {entries(sortplan.MaxEntries), true},
		"above the limit":   {entries(sortplan.MaxEntries + 1), false},
		"two stations":      {[]sortplan.Entry{entry("ds-1", "dep-1"), entry("ds-2", "dep-1")}, true},
		"repeated station":  {[]sortplan.Entry{entry("ds-1", "dep-1"), entry("ds-1", "dep-2")}, false},
		"bad station":       {[]sortplan.Entry{entry("", "dep-1")}, false},
		"bad departure":     {[]sortplan.Entry{entry("ds-1", "")}, false},
		"longest position":  {[]sortplan.Entry{long}, true},
		"position too long": {[]sortplan.Entry{tooLong}, false},
	} {
		err := sortplan.ValidateEntries(c.in)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, shared.ErrValidation)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCheckNode(t *testing.T) {
	if err := sortplan.CheckNode(network.NodeView{ID: "sc-1", Type: network.SortationCenter}); err != nil {
		t.Fatal(err)
	}
	err := sortplan.CheckNode(network.NodeView{ID: "ds-1", Type: network.DeliveryStation})
	if !errors.Is(err, sortplan.ErrNotSortationCenter) {
		t.Fatalf("err = %v", err)
	}
}

// dep leaves sc-1 at 2026-10-24 01:00 UTC, which is 2026-10-23 in Sao Paulo.
func dep(t *testing.T, origin string, kind departure.Kind) *departure.Departure {
	t.Helper()
	at := time.Date(2026, 10, 24, 1, 0, 0, 0, time.UTC)
	d, _, err := departure.Schedule(departure.Spec{
		ID: "dep-1", LaneID: "lane-1", Kind: kind, OriginNodeID: origin, DestinationNodeID: "ds-1",
		OriginType: network.SortationCenter, DestinationType: network.DeliveryStation,
		CutoffAt: at, DepartsAt: at, ArrivesAt: at.Add(time.Hour), CapacityPackages: 5,
	}, true, now)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestCheckDeparture(t *testing.T) {
	node := network.NodeView{ID: "sc-1", Type: network.SortationCenter, Timezone: "America/Sao_Paulo"}
	noZone, badZone := node, node
	noZone.Timezone, badZone.Timezone = "", "Nowhere/City"
	cancelled := dep(t, "sc-1", departure.KindLinehaul)
	if _, err := cancelled.Cancel("planner", now); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		node network.NodeView
		date string
		d    *departure.Departure
		want error
	}{
		"linehaul":     {node, "2026-10-23", dep(t, "sc-1", departure.KindLinehaul), nil},
		"air":          {node, "2026-10-23", dep(t, "sc-1", departure.KindAir), nil},
		"elsewhere":    {node, "2026-10-23", dep(t, "sc-2", departure.KindLinehaul), sortplan.ErrDepartureNotAtNode},
		"cancelled":    {node, "2026-10-23", cancelled, departure.ErrDepartureClosed},
		"pickup":       {node, "2026-10-23", dep(t, "sc-1", departure.KindPickup), shared.ErrValidation},
		"the UTC date": {node, "2026-10-24", dep(t, "sc-1", departure.KindLinehaul), shared.ErrValidation},
		"no zone":      {noZone, "2026-10-24", dep(t, "sc-1", departure.KindLinehaul), shared.ErrValidation},
		"unknown zone": {badZone, "2026-10-24", dep(t, "sc-1", departure.KindLinehaul), shared.ErrValidation},
	} {
		if err := sortplan.CheckDeparture(c.node, c.date, c.d); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
}

func TestPublishAndReplace(t *testing.T) {
	in := []sortplan.Entry{entry("ds-1", "dep-1")}
	p, evs, err := sortplan.Publish("sc-1", "2026-10-23", in, now)
	if err != nil || p.Version() != 1 || len(evs) != 1 {
		t.Fatalf("publish: %v %v", evs, err)
	}
	ev, ok := evs[0].(sortplan.SortPlanPublished)
	if !ok || ev.EventName() != "SortPlanPublished" || ev.Entity() != "sortplan" || ev.SubjectID() != "sc-1:2026-10-23" ||
		ev.AggregateVersion() != 1 || !ev.OccurredAt().Equal(now) || ev.OccurredAt().Location() != time.UTC || len(ev.Entries) != 1 {
		t.Fatalf("event = %+v", evs[0])
	}
	in[0].SortPosition = "changed by the caller"
	if p.Snapshot().Entries[0].SortPosition != "A-1" {
		t.Fatal("the plan must not alias the caller's entries")
	}
}

func TestReplace(t *testing.T) {
	p, _, err := sortplan.Publish("sc-1", "2026-10-23", []sortplan.Entry{entry("ds-1", "dep-1")}, now)
	if err != nil {
		t.Fatal(err)
	}
	evs, err := p.Replace([]sortplan.Entry{entry("ds-1", "dep-1")}, now)
	if err != nil || evs != nil || p.Version() != 1 {
		t.Fatalf("same entries: %v %v %d", evs, err, p.Version())
	}
	if evs, err = p.Replace([]sortplan.Entry{entry("ds-1", "dep-2")}, now); err != nil || len(evs) != 1 || p.Version() != 2 {
		t.Fatalf("new entries: %v %v %d", evs, err, p.Version())
	}
	if _, err = p.Replace(entries(sortplan.MaxEntries+1), now); !errors.Is(err, shared.ErrValidation) || p.Version() != 2 {
		t.Fatalf("invalid entries: %v", err)
	}
}

func TestPublishRefusals(t *testing.T) {
	var err error
	if _, _, err = sortplan.Publish("", "2026-10-23", nil, now); !errors.Is(err, shared.ErrValidation) {
		t.Fatalf("bad key: %v", err)
	}
	if _, _, err = sortplan.Publish("sc-1", "2026-10-23", entries(sortplan.MaxEntries+1), now); !errors.Is(err, shared.ErrValidation) {
		t.Fatalf("bad entries: %v", err)
	}
}

func TestRestore(t *testing.T) {
	good := sortplan.Snapshot{NodeID: "sc-1", Date: "2026-10-23", Entries: []sortplan.Entry{entry("ds-1", "dep-1")}, Revision: 1}
	p, err := sortplan.Restore(good)
	if err != nil || p.Version() != 1 || p.Snapshot().NodeID != "sc-1" || p.Snapshot().Date != "2026-10-23" {
		t.Fatalf("restore: %v", err)
	}
	badKey, badEntry, badRevision := good, good, good
	badKey.NodeID = ""
	badEntry.Entries = []sortplan.Entry{entry("", "dep-1")}
	badRevision.Revision = 0
	for _, s := range []sortplan.Snapshot{badKey, badEntry, badRevision} {
		if _, err := sortplan.Restore(s); !errors.Is(err, shared.ErrInvalidSnapshot) {
			t.Errorf("%+v: %v", s, err)
		}
	}
}
