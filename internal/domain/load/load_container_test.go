package load

import (
	"errors"
	"reflect"
	"testing"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

func TestAddContainerIsAllOrNothing(t *testing.T) {
	sched := departure.StateScheduled
	l := openLoad(t, 4)
	add(t, l, "TN0")
	for name, tc := range map[string]struct {
		id     string
		tns    []string
		active bool
		state  departure.State
		want   error
	}{
		"bad id":           {"", []string{"TN1"}, false, sched, shared.ErrValidation},
		"empty":            {"c-1", nil, false, sched, shared.ErrValidation},
		"departure closed": {"c-1", []string{"TN1"}, false, departure.StateClosed, shared.ErrIllegalTransition},
		"elsewhere":        {"c-1", []string{"TN1"}, true, sched, ErrPackageAlreadyLoaded},
		"already on":       {"c-1", []string{"TN1", "TN0"}, false, sched, ErrPackageAlreadyLoaded},
		"over capacity":    {"c-1", []string{"TN1", "TN2", "TN3", "TN4"}, false, sched, ErrLoadOverCapacity},
	} {
		before := l.Snapshot()
		added, err := l.AddContainer(tc.id, tc.tns, tc.active, tc.state)
		if added || !errors.Is(err, tc.want) || !reflect.DeepEqual(before, l.Snapshot()) {
			t.Errorf("%s: added %v, err %v, load %+v", name, added, err, l.Snapshot())
		}
	}
	v := l.Version()
	added, err := l.AddContainer("c-1", []string{"TN1", "TN2", "TN3"}, false, sched)
	if !added || err != nil || l.Version() != v+1 || l.PackageCount() != 4 || !l.HasContainer("c-1") || l.HasContainer("c-2") {
		t.Fatalf("exactly full: %v %v %+v", added, err, l.Snapshot())
	}
	if added, err = l.AddContainer("c-1", []string{"TN1"}, false, sched); added || err != nil || l.Version() != v+1 {
		t.Fatalf("repeat: %v %v", added, err)
	}
	assertContainersRestore(t, l)
}

func assertContainersRestore(t *testing.T, l *Load) {
	t.Helper()
	got, err := Restore(l.Snapshot())
	if err != nil || !reflect.DeepEqual(got.Snapshot(), l.Snapshot()) {
		t.Fatalf("restore: %v", err)
	}
	for name, ids := range map[string][]string{"invalid": {""}, "repeated": {"c-1", "c-1"}} {
		s := l.Snapshot()
		s.ContainerIDs = ids
		if _, err := Restore(s); !errors.Is(err, shared.ErrInvalidSnapshot) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
