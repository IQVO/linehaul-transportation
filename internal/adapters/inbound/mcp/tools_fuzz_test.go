package mcp

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/memory"
	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
)

var propNow = time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)

type propSeed struct {
	id, dest string
	in       time.Duration
}

// propDeps is a read service over a store with six departures: two origins, two destinations, and
// two sharing one cutoff instant (so the departureId tie-break matters).
func propDeps(tb testing.TB) (Deps, []propSeed) {
	tb.Helper()
	store := memory.NewStore()
	seeds := []propSeed{
		{"dep-a", "n-b", time.Hour}, {"dep-b", "n-c", time.Hour}, {"dep-c", "n-b", 2 * time.Hour},
		{"dep-d", "n-c", 3 * time.Hour}, {"dep-e", "n-b", 30 * time.Minute}, {"dep-f", "n-c", 4 * time.Hour},
	}
	for i, s := range seeds {
		origin := "n-a"
		if i%3 == 2 {
			origin = "n-z"
		}
		d, _, err := departure.Schedule(departure.Spec{
			ID: departure.ID(s.id), LaneID: "lane-1", Kind: departure.KindLinehaul, OriginNodeID: origin, DestinationNodeID: s.dest,
			OriginType: network.SortationCenter, DestinationType: network.SortationCenter,
			CutoffAt: propNow.Add(s.in), DepartsAt: propNow.Add(s.in), ArrivesAt: propNow.Add(s.in + time.Hour), CapacityPackages: 5,
		}, true, propNow)
		if err != nil {
			tb.Fatal(err)
		}
		if err := store.Departures().Save(context.Background(), d); err != nil {
			tb.Fatal(err)
		}
	}
	return Deps{Departures: usecases.New(usecases.Deps{Departures: store.Departures()})}, seeds
}

// FuzzListDeparturesArgs: any filter text and limit either fails with a validation error (a limit
// outside 0..1000, an unparsable instant, from after to; never an internal error) or returns exactly
// the seeded departures that match origin, destination and [from, to) on cutoffAt, ordered by
// cutoffAt then id, cut at the limit (default 500).
func FuzzListDeparturesArgs(f *testing.F) {
	f.Add("n-a", "n-b", "2026-10-24T12:00:00Z", "2026-10-24T14:00:00Z", 3)
	f.Add("", "", "", "", 0)
	f.Add("", "", "2026-10-24T14:00:00Z", "2026-10-24T12:00:00Z", 1)
	f.Add("", "", "yesterday", "", -1)
	f.Add("", "n-c", "", "2026-10-24T16:00:00+02:00", 1001)
	d, seeds := propDeps(f)
	f.Fuzz(func(t *testing.T, origin, dest, from, to string, limit int) {
		got, err := d.listDepartures(context.Background(), listDeparturesInput{Origin: origin, Destination: dest, From: from, To: to, Limit: limit})
		fromT, fromErr := parseOptional(from)
		toT, toErr := parseOptional(to)
		bad := limit < 0 || limit > 1000 || fromErr != nil || toErr != nil || (fromT != nil && toT != nil && fromT.After(*toT))
		if bad {
			if err == nil || !strings.HasPrefix(err.Error(), "validation-failed:") {
				t.Fatalf("invalid arguments gave err = %v, want validation-failed", err)
			}
			return
		}
		if err != nil {
			t.Fatalf("valid arguments failed: %v", err)
		}
		want := propExpected(seeds, origin, dest, fromT, toT, limit)
		var ids []string
		for _, v := range got.Departures {
			ids = append(ids, v.DepartureID)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
	})
}

func parseOptional(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// propExpected filters the fixture list the plain way.
func propExpected(seeds []propSeed, origin, dest string, from, to *time.Time, limit int) []string {
	type row struct {
		id     string
		cutoff time.Time
	}
	var rows []row
	for i, s := range seeds {
		o := "n-a"
		if i%3 == 2 {
			o = "n-z"
		}
		cutoff := propNow.Add(s.in)
		switch {
		case origin != "" && o != origin, dest != "" && s.dest != dest:
		case from != nil && cutoff.Before(*from), to != nil && !cutoff.Before(*to):
		default:
			rows = append(rows, row{s.id, cutoff})
		}
	}
	slices.SortFunc(rows, func(a, b row) int { return cmp.Or(a.cutoff.Compare(b.cutoff), cmp.Compare(a.id, b.id)) })
	if limit == 0 {
		limit = 500
	}
	var ids []string
	for _, r := range rows[:min(len(rows), limit)] {
		ids = append(ids, r.id)
	}
	return ids
}

// FuzzGetDepartureID: any id answers with the seeded departure of that exact id or a not-found /
// validation error, never an internal error and never a different departure.
func FuzzGetDepartureID(f *testing.F) {
	for _, s := range []string{"dep-a", "DEP-A", "", " ", "dep-a ", "nul\x00", "dep-z"} {
		f.Add(s)
	}
	d, _ := propDeps(f)
	f.Fuzz(func(t *testing.T, id string) {
		v, err := d.getDeparture(context.Background(), departureIDInput{DepartureID: id})
		if err != nil {
			if !strings.HasPrefix(err.Error(), "not-found:") && !strings.HasPrefix(err.Error(), "validation-failed:") {
				t.Fatalf("get_departure(%q) failed with %v, want not-found or validation-failed", id, err)
			}
			return
		}
		if v.DepartureID != id {
			t.Fatalf("get_departure(%q) returned %q", id, v.DepartureID)
		}
	})
}
