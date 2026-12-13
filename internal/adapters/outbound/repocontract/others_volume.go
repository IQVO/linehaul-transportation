package repocontract

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/volume"
)

var volumeCases = []named{
	{"a saved row round-trips and a miss is ErrNotFound", volRoundTrip},
	{"versions: one save per unit of work, from the previous version", volVersions},
	{"FindByTracking and ListBookedOn", volQueries},
	{"ListFailedByNode lists FAILED rows oldest failure first", volFailedByNode},
}

func volRoundTrip(t *testing.T, f Fixture) {
	ctx := context.Background()
	v := NewVolume(t, "asg-1", "n-fc", "dep-1")
	_, _ = v.AddTracking("TN1")
	_, _ = v.AddTracking("TN2")
	noErr(t, v.Book("dep-1"))
	noErr(t, f.Volumes.Save(ctx, v))
	got, err := f.Volumes.Get(ctx, "asg-1")
	noErr(t, err)
	if !reflect.DeepEqual(got.Snapshot(), v.Snapshot()) {
		t.Fatalf("round trip: %+v != %+v", got.Snapshot(), v.Snapshot())
	}
	_, err = f.Volumes.Get(ctx, "asg-9")
	wantErr(t, err, ports.ErrNotFound)
}

func volVersions(t *testing.T, f Fixture) {
	ctx := context.Background()
	v := NewVolume(t, "asg-1", "n-fc", "dep-1")
	noErr(t, f.Volumes.Save(ctx, v))
	wantErr(t, f.Volumes.Save(ctx, NewVolume(t, "asg-1", "n-fc", "dep-1")), ports.ErrConcurrentUpdate)
	a, _ := f.Volumes.Get(ctx, "asg-1")
	b, _ := f.Volumes.Get(ctx, "asg-1")
	_, _ = a.AddTracking("TN1")
	noErr(t, f.Volumes.Save(ctx, a))
	_, _ = b.AddTracking("TN2")
	wantErr(t, f.Volumes.Save(ctx, b), ports.ErrConcurrentUpdate)
	got, _ := f.Volumes.Get(ctx, "asg-1")
	if got.Version() != 2 || strings.Join(got.TrackingNumbers(), ",") != "TN1" {
		t.Fatalf("stored = %+v", got.Snapshot())
	}
}

func volQueries(t *testing.T, f Fixture) {
	ctx := context.Background()
	for _, c := range []struct{ asg, dep, tn string }{{"asg-b", "dep-1", "TN-b"}, {"asg-a", "dep-1", "TN-a"}, {"asg-c", "dep-2", "TN-c"}} {
		v := NewVolume(t, c.asg, "n-fc", c.dep)
		_, _ = v.AddTracking(c.tn)
		noErr(t, v.Book(departure.ID(c.dep)))
		noErr(t, f.Volumes.Save(ctx, v))
	}
	cancelled, _ := f.Volumes.Get(ctx, "asg-b")
	cancelled.Cancel()
	noErr(t, f.Volumes.Save(ctx, cancelled))
	got, err := f.Volumes.FindByTracking(ctx, "TN-c")
	noErr(t, err)
	if got.AssignmentID() != "asg-c" {
		t.Fatalf("found %s", got.AssignmentID())
	}
	_, err = f.Volumes.FindByTracking(ctx, "TN-none")
	wantErr(t, err, ports.ErrNotFound)
	booked, err := f.Volumes.ListBookedOn(ctx, "dep-1")
	noErr(t, err)
	if len(booked) != 1 || booked[0].AssignmentID() != "asg-a" {
		t.Fatalf("a cancelled row is not BOOKED: %d rows", len(booked))
	}
	none, err := f.Volumes.ListBookedOn(ctx, "dep-9")
	noErr(t, err)
	if none == nil || len(none) != 0 {
		t.Fatalf("no rows is an empty list: %v", none)
	}
}

const (
	failNode  = "n-fc"
	failFirst = "asg-1"
	failDep   = "dep-1"
	failSec   = "asg-2"
)

func volFailedByNode(t *testing.T, f Fixture) {
	ctx := context.Background()
	base := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
	seedFailed(t, f, base)
	got, err := f.Volumes.ListFailedByNode(ctx, failNode, 10)
	noErr(t, err)
	var ids []string
	for _, v := range got {
		ids = append(ids, v.AssignmentID())
	}
	if !reflect.DeepEqual(ids, []string{failFirst, failSec, "asg-3"}) {
		t.Fatalf("FIFO of the node = %v", ids)
	}
	if got[0].FailedOn() != failDep || got[0].FailedReason() != volume.ReasonDepartureFull || !got[0].FailedAt().Equal(base.Add(time.Minute)) {
		t.Fatalf("failure record = %+v", got[0].Snapshot())
	}
	limited, err := f.Volumes.ListFailedByNode(ctx, failNode, 2)
	noErr(t, err)
	if len(limited) != 2 || limited[1].AssignmentID() != failSec {
		t.Fatalf("limit: %d rows", len(limited))
	}
	none, err := f.Volumes.ListFailedByNode(ctx, "n-none", 10)
	noErr(t, err)
	if none == nil || len(none) != 0 {
		t.Fatalf("no rows is an empty list: %v", none)
	}
	assertReseatLeavesTheList(t, f, got[0], base)
}

// seedFailed saves three FAILED rows of n-fc (out of order), one of another
// node and one BOOKED row.
func seedFailed(t *testing.T, f Fixture, base time.Time) {
	t.Helper()
	for _, c := range []struct {
		asg, node string
		at        time.Duration
		fail      bool
	}{
		{"asg-3", failNode, 3 * time.Minute, true},
		{failFirst, failNode, time.Minute, true},
		{failSec, failNode, 2 * time.Minute, true},
		{"asg-4", "n-other", 0, true},
		{"asg-5", failNode, 0, false},
	} {
		v := NewVolume(t, c.asg, c.node, failDep)
		if c.fail {
			_, err := v.Fail(failDep, volume.ReasonDepartureFull, base.Add(c.at))
			noErr(t, err)
		} else {
			noErr(t, v.Book(failDep))
		}
		noErr(t, f.Volumes.Save(context.Background(), v))
	}
}

// assertReseatLeavesTheList: a re-seated row leaves the list and forgets the failure.
func assertReseatLeavesTheList(t *testing.T, f Fixture, re *volume.ExpectedVolume, base time.Time) {
	t.Helper()
	ctx := context.Background()
	_, err := re.Rebook(re.FailedOn(), "dep-2", base)
	noErr(t, err)
	noErr(t, f.Volumes.Save(ctx, re))
	after, err := f.Volumes.ListFailedByNode(ctx, failNode, 10)
	noErr(t, err)
	if len(after) != 2 || after[0].AssignmentID() != failSec {
		t.Fatalf("after re-seat: %d rows", len(after))
	}
	back, err := f.Volumes.Get(ctx, failFirst)
	noErr(t, err)
	if back.FailedOn() != "" || !back.FailedAt().IsZero() {
		t.Fatalf("failure not cleared: %+v", back.Snapshot())
	}
}
