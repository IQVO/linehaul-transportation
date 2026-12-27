package container_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/container"
	"github.com/claudioed/linehaul-transportation/internal/domain/load"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

var now = time.Date(2026, 10, 23, 12, 0, 0, 0, time.FixedZone("BRT", -3*3600))

func open(t *testing.T) *container.Container {
	t.Helper()
	c, err := container.Open("container-1", "sc-1", container.KindCage, "ds-1")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func add(t *testing.T, c *container.Container, tn string, want bool) {
	t.Helper()
	added, err := c.AddPackage(tn, false, false)
	if err != nil || added != want {
		t.Fatalf("AddPackage(%s) = %v, %v", tn, added, err)
	}
}

func TestOpenValidates(t *testing.T) {
	for _, k := range []container.Kind{container.KindBag, container.KindCage, container.KindPallet} {
		if _, err := container.Open("c", "n", k, "s"); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
	}
	for name, a := range map[string][4]string{
		"id": {"", "n", "BAG", "s"}, "node": {"c", "", "BAG", "s"}, "station": {"c", "n", "BAG", " "}, "kind": {"c", "n", "BOX", "s"},
	} {
		if _, err := container.Open(container.ID(a[0]), a[1], container.Kind(a[2]), a[3]); !errors.Is(err, shared.ErrValidation) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	c := open(t)
	if c.ID() != "container-1" || c.State() != container.StateOpen || c.Version() != 1 || c.Snapshot().TrackingNumbers == nil {
		t.Fatalf("opened = %+v", c.Snapshot())
	}
}

func TestAddPackage(t *testing.T) {
	c := open(t)
	add(t, c, "TN1", true)
	add(t, c, "TN1", false)
	add(t, c, strings.Repeat("x", load.MaxTrackingNumber), true)
	if c.Version() != 3 || len(c.Snapshot().TrackingNumbers) != 2 {
		t.Fatalf("container = %+v", c.Snapshot())
	}
	// A repeat scan is a no-op even when the package is meanwhile on a load.
	if added, err := c.AddPackage("TN1", true, true); added || err != nil {
		t.Fatalf("repeat = %v, %v", added, err)
	}
	for _, tc := range []struct {
		tn                string
		contained, onLoad bool
		want              error
	}{
		{"TN2", true, false, container.ErrPackageAlreadyContained},
		{"TN2", false, true, load.ErrPackageAlreadyLoaded},
		{"", false, false, shared.ErrValidation},
		{strings.Repeat("x", load.MaxTrackingNumber+1), false, false, shared.ErrValidation},
	} {
		if added, err := c.AddPackage(tc.tn, tc.contained, tc.onLoad); added || !errors.Is(err, tc.want) {
			t.Errorf("AddPackage(%q) = %v, %v, want %v", tc.tn, added, err, tc.want)
		}
	}
	if c.Version() != 3 {
		t.Fatalf("a refusal changed the version to %d", c.Version())
	}
}

func TestCloseRaisesTheManifestOnce(t *testing.T) {
	c := open(t)
	if _, err := c.Close(now); !errors.Is(err, container.ErrContainerEmpty) || c.Version() != 1 {
		t.Fatalf("empty close: %v", err)
	}
	add(t, c, "TN1", true)
	evs, err := c.Close(now)
	if err != nil {
		t.Fatal(err)
	}
	want := []shared.Event{container.ContainerClosed{
		Header: shared.Header{Version: 3, At: now.UTC()}, ContainerID: "container-1", NodeID: "sc-1", Kind: container.KindCage,
		StationNodeID: "ds-1", TrackingNumbers: []string{"TN1"}, ClosedAt: now.UTC(),
	}}
	if !reflect.DeepEqual(evs, want) || c.State() != container.StateClosed {
		t.Fatalf("events = %+v", evs)
	}
	if evs[0].EventName() != "ContainerClosed" || evs[0].Entity() != "container" || evs[0].SubjectID() != "container-1" {
		t.Fatalf("event identity = %+v", evs[0])
	}
	if _, err := c.Close(now); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("second close: %v", err)
	}
	if _, err := c.AddPackage("TN1", false, false); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("scan into closed: %v", err)
	}
}

func TestRestore(t *testing.T) {
	c := open(t)
	add(t, c, "TN1", true)
	openSnap := c.Snapshot()
	if _, err := c.Close(now); err != nil {
		t.Fatal(err)
	}
	for _, s := range []container.Snapshot{openSnap, c.Snapshot()} {
		got, err := container.Restore(s)
		if err != nil || !reflect.DeepEqual(got.Snapshot(), s) {
			t.Fatalf("restore %+v = %v", s, err)
		}
	}
	first := openSnap
	first.Version = 1
	if _, err := container.Restore(first); err != nil {
		t.Fatalf("version 1: %v", err)
	}
	for name, mutate := range map[string]func(*container.Snapshot){
		"id":             func(s *container.Snapshot) { s.ID = "" },
		"kind":           func(s *container.Snapshot) { s.Kind = "BOX" },
		"state":          func(s *container.Snapshot) { s.State = "LOST" },
		"open closedAt":  func(s *container.Snapshot) { s.ClosedAt = now },
		"closed no time": func(s *container.Snapshot) { s.State = container.StateClosed },
		"closed empty": func(s *container.Snapshot) {
			s.State, s.ClosedAt, s.TrackingNumbers = container.StateClosed, now, nil
		},
		"version":  func(s *container.Snapshot) { s.Version = 0 },
		"repeated": func(s *container.Snapshot) { s.TrackingNumbers = []string{"a", "a"} },
		"blank":    func(s *container.Snapshot) { s.TrackingNumbers = []string{""} },
	} {
		s := openSnap
		mutate(&s)
		if _, err := container.Restore(s); !errors.Is(err, shared.ErrInvalidSnapshot) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
