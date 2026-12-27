package misroute_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/misroute"
)

func TestCheckContainer(t *testing.T) {
	for name, tc := range map[string]struct {
		station string
		refused bool
	}{"unknown station": {"", false}, "same station": {"ds-1", false}, "another station": {"ds-2", true}} {
		s := misroute.Scan{TrackingNumber: "TN1", StationNodeID: tc.station, ContainerID: "c-1", ContainerStationNodeID: "ds-1"}
		assertRefusal(t, name, s.CheckContainer(), s, tc.refused, "container c-1 is for station ds-1")
	}
}

func TestCheckLoad(t *testing.T) {
	base := misroute.Scan{TrackingNumber: "TN1", StationNodeID: "ds-2", LoadID: "l-1", DepartureID: "dep-1",
		DepartureDestinationNodeID: "sc-2", PlannedDepartureID: "dep-2"}
	for name, tc := range map[string]struct {
		change  func(*misroute.Scan)
		refused bool
	}{
		"another departure planned": {func(*misroute.Scan) {}, true},
		"unknown station":           {func(s *misroute.Scan) { s.StationNodeID = "" }, false},
		"nothing planned":           {func(s *misroute.Scan) { s.PlannedDepartureID = "" }, false},
		"this departure planned":    {func(s *misroute.Scan) { s.PlannedDepartureID = "dep-1" }, false},
		"load ends at the station":  {func(s *misroute.Scan) { s.DepartureDestinationNodeID = "ds-2" }, false},
	} {
		s := base
		tc.change(&s)
		assertRefusal(t, name, s.CheckLoad(), s, tc.refused, "departure dep-2, not dep-1")
	}
}

func assertRefusal(t *testing.T, name string, err error, s misroute.Scan, refused bool, detail string) {
	t.Helper()
	if !refused {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		return
	}
	var r *misroute.RefusalError
	if !errors.As(err, &r) || !errors.Is(err, misroute.ErrPackageMisrouted) || r.Scan != s {
		t.Fatalf("%s: error = %v", name, err)
	}
	for _, want := range []string{"TN1", s.StationNodeID, detail} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %q does not name %q", name, err, want)
		}
	}
}

func TestRecordRaisesPackageMisrouted(t *testing.T) {
	now := time.Date(2026, 10, 23, 9, 0, 0, 0, time.FixedZone("BRT", -3*3600))
	s := misroute.Scan{TrackingNumber: "TN1", NodeID: "sc-1", StationNodeID: "ds-2"}
	m, evs := misroute.Record("m-1", s, now)
	if m.ID != "m-1" || m.Scan != s || !m.DetectedAt.Equal(now) || m.DetectedAt.Location() != time.UTC {
		t.Fatalf("misroute = %+v", m)
	}
	if len(evs) != 1 {
		t.Fatalf("events = %v", evs)
	}
	e, ok := evs[0].(misroute.PackageMisrouted)
	if !ok || e.Scan != s || e.SubjectID() != "m-1" || e.EventName() != "PackageMisrouted" || e.Entity() != "misroute" ||
		e.AggregateVersion() != 1 || !e.OccurredAt().Equal(now) {
		t.Fatalf("event = %+v", evs[0])
	}
}
