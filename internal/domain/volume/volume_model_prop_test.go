package volume

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

var (
	vmT0   = time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
	vmZone = time.FixedZone("BRT", -3*60*60)
)

// vmID is an id with the validity the documented rule gives it (1 to 64 of A-Za-z0-9._:-, starting
// alphanumeric); stated here, not derived from shared.ValidID.
type vmID struct {
	v     string
	valid bool
}

var (
	vmValidIDs   = []string{"dep-1", "dep-2", "n-1", "o:1.x_y"}
	vmInvalidIDs = []string{"", "bad id", "-lead", "nul\x00"}
	vmTrackings  = []vmID{{"TN1", true}, {"TN2", true}, {"TN3", true}, {"", false}, {" TN1", false}, {"tab\t", false}}
	vmReasons    = []Reason{ReasonDepartureCancelled, ReasonDepartureClosed, ReasonDepartureFull, ReasonDepartureUnknown}
)

// vmModel is the oracle of one ExpectedVolume (ADR 0002 A13 to A18, ADR 0017): the facts, the
// state, the booking, the failure record, the labels and the stored version plus "changed since".
type vmModel struct {
	facts        Facts
	releaseNo    int
	state        State
	bookedOn     departure.ID
	trackings    []string
	failedOn     departure.ID
	failedReason Reason
	failedAt     time.Time
	stored       int64
	dirty        bool
}

type vmHarness struct {
	v   *ExpectedVolume
	m   vmModel
	cov *modelCoverage
}

func (m *vmModel) version() int64 {
	if m.dirty {
		return m.stored + 1
	}
	return m.stored
}

func (m *vmModel) clearFailure() { m.failedOn, m.failedReason, m.failedAt = "", "", time.Time{} }

// id draws a valid id four times out of five.
func vmDrawID(t *rapid.T, label string) vmID {
	if rapid.IntRange(0, 4).Draw(t, label+"Valid") > 0 {
		return vmID{rapid.SampledFrom(vmValidIDs).Draw(t, label), true}
	}
	return vmID{rapid.SampledFrom(vmInvalidIDs).Draw(t, label), false}
}

// vmDrawFacts draws order-sourcing facts: all valid three times out of four, otherwise at most one
// broken field (an invalid id or a group number of 0 or past the int32 range).
func vmDrawFacts(t *rapid.T) (Facts, bool) {
	f := Facts{
		OrderID: rapid.SampledFrom([]string{"ord-1", "ord-2"}).Draw(t, "order"), GroupNo: rapid.SampledFrom([]int{1, 2, shared.MaxInt32}).Draw(t, "group"),
		NodeID: rapid.SampledFrom([]string{"n-1", "n-2"}).Draw(t, "node"), DepartureID: departure.ID(rapid.SampledFrom(vmValidIDs[:2]).Draw(t, "dep")),
	}
	switch rapid.IntRange(0, 15).Draw(t, "factsFault") {
	case 0:
		f.OrderID = rapid.SampledFrom(vmInvalidIDs).Draw(t, "badOrder")
	case 1:
		f.NodeID = rapid.SampledFrom(vmInvalidIDs).Draw(t, "badNode")
	case 2:
		f.DepartureID = departure.ID(rapid.SampledFrom(vmInvalidIDs).Draw(t, "badDep"))
	case 3:
		f.GroupNo = rapid.SampledFrom([]int{0, -1, shared.MaxInt32 + 1}).Draw(t, "badGroup")
	default:
		return f, true
	}
	return f, false
}

func (h *vmHarness) at(t *rapid.T) time.Time {
	at := vmT0.Add(time.Duration(rapid.IntRange(0, 600).Draw(t, "atMin")) * time.Minute)
	if rapid.Bool().Draw(t, "atZoned") {
		at = at.In(vmZone)
	}
	return at
}

// outcome checks one command's (changed, err) answer: a predicted refusal is that error and
// reports no change; otherwise changed must be the model's prediction.
func (h *vmHarness) outcome(t *rapid.T, label string, want error, wantChanged, changed bool, err error) {
	if want != nil {
		if !errors.Is(err, want) || changed {
			t.Fatalf("%s: changed=%v err=%v, want %v (model %+v)", label, changed, err, want, h.m)
		}
		h.cov.ran("err:" + label)
		return
	}
	if err != nil || changed != wantChanged {
		t.Fatalf("%s: changed=%v err=%v, want changed=%v (model %+v)", label, changed, err, wantChanged, h.m)
	}
	h.cov.ran("ok:" + label)
}

func (h *vmHarness) release(t *rapid.T) {
	f, valid := vmDrawFacts(t)
	r := h.m.releaseNo
	no := rapid.SampledFrom([]int{r - 1, r, r, r + 1, r + 1, 0, 1, 2, shared.MaxInt32, shared.MaxInt32 + 1}).Draw(t, "releaseNo")
	if h.m.state == StateReleased && r > 1 && rapid.IntRange(0, 2).Draw(t, "older") == 0 {
		no = r - 1 // an older release of a RELEASED row: rare otherwise, since most commands leave RELEASED
	}
	var want error
	label, apply := "release", true
	switch {
	case !valid:
		label, want = "release:facts", shared.ErrValidation
	case no < 1 || no > shared.MaxInt32:
		label, want = "release:no", shared.ErrValidation
	case h.m.state != StateUnknown && h.m.state != StateReleased:
		label, apply = "release:ignored-state", false
	case no < h.m.releaseNo:
		label, apply = "release:ignored-older", false
	}
	changed, err := h.v.Release(f, no)
	h.outcome(t, label, want, apply, changed, err)
	if want == nil && apply {
		h.m.facts, h.m.releaseNo, h.m.state, h.m.dirty = f, no, StateReleased, true
	}
}

func (h *vmHarness) reassign(t *rapid.T) {
	node := vmDrawID(t, "toNode")
	var want error
	label, apply := "reassign", true
	switch {
	case !node.valid:
		label, want = "reassign:id", shared.ErrValidation
	case h.m.state != StateReleased:
		label, apply = "reassign:ignored", false
	}
	changed, err := h.v.Reassign(node.v)
	h.outcome(t, label, want, apply, changed, err)
	if want == nil && apply {
		h.m.facts.NodeID, h.m.facts.DepartureID, h.m.dirty = node.v, "", true
	}
}

// cancel is idempotent: the first call on a live row changes it (a booking stays in place, A16),
// a repeat changes nothing.
func (h *vmHarness) cancel(t *rapid.T) {
	if rapid.IntRange(0, 2).Draw(t, "cancelGate") > 0 {
		return // Cancel ends most of the lifecycle: run it one time in three
	}
	apply := h.m.state != StateCancelled
	label := "cancel"
	if !apply {
		label = "cancel:again"
	}
	h.outcome(t, label, nil, apply, h.v.Cancel(), nil)
	if apply {
		h.m.state, h.m.dirty = StateCancelled, true
		h.m.clearFailure()
	}
}

func (h *vmHarness) lock(t *rapid.T) {
	f, valid := vmDrawFacts(t)
	var want error
	label, apply := "lock", true
	switch {
	case !valid:
		label, want = "lock:facts", shared.ErrValidation
	case h.m.state == StateCancelled || h.m.state == StateBooked:
		label, apply = "lock:no-booking", false
	}
	need, err := h.v.Lock(f)
	h.outcome(t, label, want, apply, need, err)
	if want == nil && apply {
		h.m.facts, h.m.dirty = f, true
	}
}

func (h *vmHarness) book(t *rapid.T) {
	on := vmDrawID(t, "on")
	var want error
	label := "book"
	switch {
	case h.m.state == StateBooked || h.m.state == StateCancelled:
		label, want = "book:state", shared.ErrIllegalTransition
	case !on.valid:
		label, want = "book:id", shared.ErrValidation
	}
	err := h.v.Book(departure.ID(on.v))
	h.outcome(t, label, want, false, false, err)
	if want == nil {
		h.m.state, h.m.bookedOn, h.m.dirty = StateBooked, departure.ID(on.v), true
		h.m.clearFailure()
	}
}

// predictRebook: a CANCELLED row, or a BOOKED row moved from another departure than the one it
// sits on, is illegal; then the ids are validated.
func (h *vmHarness) predictRebook(from, to vmID) (string, error) {
	switch {
	case h.m.state == StateCancelled:
		return "rebook:cancelled", shared.ErrIllegalTransition
	case h.m.state == StateBooked && h.m.bookedOn != departure.ID(from.v):
		return "rebook:wrong-from", shared.ErrIllegalTransition
	case !from.valid || !to.valid:
		return "rebook:ids", shared.ErrValidation
	}
	return "rebook:" + string(h.m.state), nil
}

func (h *vmHarness) rebook(t *rapid.T) {
	from := vmDrawID(t, "from")
	if h.m.bookedOn != "" && rapid.Bool().Draw(t, "fromBooked") {
		from = vmID{string(h.m.bookedOn), true}
	}
	to := vmDrawID(t, "to")
	at := h.at(t)
	label, want := h.predictRebook(from, to)
	evs, err := h.v.Rebook(departure.ID(from.v), departure.ID(to.v), at)
	h.outcome(t, label, want, false, false, err)
	if want != nil {
		if evs != nil {
			t.Fatalf("%s: a refused Rebook raised %v", label, evs)
		}
		return
	}
	h.m.state, h.m.bookedOn, h.m.dirty = StateBooked, departure.ID(to.v), true
	h.m.clearFailure()
	wantEvs := []shared.Event{BookingMoved{
		Header: shared.Header{Version: h.m.version(), At: at.UTC()}, AssignmentID: "as-1", FromDepartureID: departure.ID(from.v), ToDepartureID: departure.ID(to.v),
	}}
	if !reflect.DeepEqual(evs, wantEvs) {
		t.Fatalf("Rebook events %#v, want %#v", evs, wantEvs)
	}
}

func (h *vmHarness) fail(t *rapid.T) {
	on := vmDrawID(t, "on")
	reason := rapid.SampledFrom(append([]Reason{"", "OTHER"}, vmReasons...)).Draw(t, "reason")
	at := h.at(t)
	var want error
	label := "fail"
	switch {
	case h.m.state == StateCancelled:
		label, want = "fail:state", shared.ErrIllegalTransition
	case !on.valid || reason == "" || reason == "OTHER":
		label, want = "fail:args", shared.ErrValidation
	}
	evs, err := h.v.Fail(departure.ID(on.v), reason, at)
	h.outcome(t, label, want, false, false, err)
	if want != nil {
		if evs != nil {
			t.Fatalf("%s: a refused Fail raised %v", label, evs)
		}
		return
	}
	h.m.state, h.m.bookedOn, h.m.dirty = StateFailed, "", true
	h.m.failedOn, h.m.failedReason, h.m.failedAt = departure.ID(on.v), reason, at.UTC()
	wantEvs := []shared.Event{BookingFailed{
		Header: shared.Header{Version: h.m.version(), At: at.UTC()}, AssignmentID: "as-1", DepartureID: departure.ID(on.v), Reason: reason,
	}}
	if !reflect.DeepEqual(evs, wantEvs) {
		t.Fatalf("Fail events %#v, want %#v", evs, wantEvs)
	}
}

func (h *vmHarness) addTracking(t *rapid.T) {
	tn := rapid.SampledFrom(vmTrackings).Draw(t, "tn")
	var want error
	label, apply := "track", true
	switch {
	case !tn.valid:
		label, want = "track:invalid", shared.ErrValidation
	case slices.Contains(h.m.trackings, tn.v):
		label, apply = "track:again", false
	}
	added, err := h.v.AddTracking(tn.v)
	h.outcome(t, label, want, apply, added, err)
	if want == nil && apply {
		h.m.trackings, h.m.dirty = append(h.m.trackings, tn.v), true
	}
}

func (h *vmHarness) removeTracking(t *rapid.T) {
	tn := rapid.SampledFrom(vmTrackings).Draw(t, "tn")
	i := slices.Index(h.m.trackings, tn.v)
	label := "untrack"
	if i < 0 {
		label = "untrack:unknown"
	}
	h.outcome(t, label, nil, i >= 0, h.v.RemoveTracking(tn.v), nil)
	if i >= 0 {
		h.m.trackings, h.m.dirty = slices.Delete(h.m.trackings, i, i+1), true
	}
}

// save is the repository round trip: Save writes Version() and the next load restores that row, so
// the stored version moves on and nothing is pending. A row nothing changed yet (version 0) is not
// saved (O1).
func (h *vmHarness) save(t *rapid.T) {
	if h.m.version() == 0 {
		return
	}
	back, err := Restore(h.v.Snapshot())
	if err != nil {
		t.Fatalf("save/reload: %v", err)
	}
	h.v, h.m.stored, h.m.dirty = back, h.m.version(), false
	h.cov.ran("ok:save")
}

// legacy turns a FAILED row into one saved before ADR 0017 (no failure record): FailedOn then
// falls back to the planned departure.
func (h *vmHarness) legacy(t *rapid.T) {
	if h.m.state != StateFailed || h.m.version() == 0 {
		return
	}
	s := h.v.Snapshot()
	s.FailedOn, s.FailedReason, s.FailedAt = "", "", time.Time{}
	back, err := Restore(s)
	if err != nil {
		t.Fatalf("a pre-ADR-0017 FAILED row does not restore: %v", err)
	}
	h.v, h.m.stored, h.m.dirty = back, h.m.version(), false
	h.m.clearFailure()
	h.cov.ran("ok:legacy")
}

func (h *vmHarness) wantSnapshot() Snapshot {
	return Snapshot{
		AssignmentID: "as-1", OrderID: h.m.facts.OrderID, GroupNo: h.m.facts.GroupNo, NodeID: h.m.facts.NodeID,
		DepartureID: h.m.facts.DepartureID, ReleaseNo: h.m.releaseNo, BookedOn: h.m.bookedOn, State: h.m.state,
		TrackingNumbers: append([]string{}, h.m.trackings...), Version: h.m.version(),
		FailedOn: h.m.failedOn, FailedReason: h.m.failedReason, FailedAt: h.m.failedAt,
	}
}

type vmView struct {
	ID, Node        string
	State           State
	Planned, Booked departure.ID
	FailedOn        departure.ID
	FailedReason    Reason
	FailedAt        time.Time
	Trackings       string
	Version         int64
}

func vmViewOf(v *ExpectedVolume) vmView {
	return vmView{
		ID: v.AssignmentID(), Node: v.NodeID(), State: v.State(), Planned: v.PlannedDepartureID(), Booked: v.BookedOn(),
		FailedOn: v.FailedOn(), FailedReason: v.FailedReason(), FailedAt: v.FailedAt(), Trackings: fmt.Sprint(v.TrackingNumbers()), Version: v.Version(),
	}
}

// check is the invariant action: every getter and the persisted form equal the model, a BOOKED row
// (and only a BOOKED or CANCELLED one) names a departure, only a FAILED row has a failure record,
// and every row that has a version restores to itself.
func (h *vmHarness) check(t *rapid.T) {
	failedOn := h.m.failedOn
	if h.m.state == StateFailed && failedOn == "" {
		failedOn = h.m.facts.DepartureID // documented fallback of a pre-ADR-0017 row
	}
	wantView := vmView{
		ID: "as-1", Node: h.m.facts.NodeID, State: h.m.state, Planned: h.m.facts.DepartureID, Booked: h.m.bookedOn,
		FailedOn: failedOn, FailedReason: h.m.failedReason, FailedAt: h.m.failedAt, Trackings: fmt.Sprint(h.m.trackings), Version: h.m.version(),
	}
	if got := vmViewOf(h.v); got != wantView {
		t.Fatalf("getters %+v, model %+v", got, wantView)
	}
	if (h.m.state == StateBooked) != (h.m.bookedOn != "") && h.m.state != StateCancelled {
		t.Fatalf("state %s with bookedOn %q", h.m.state, h.m.bookedOn)
	}
	want := h.wantSnapshot()
	if got := h.v.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("snapshot %+v, model %+v", got, want)
	}
	if want.Version == 0 {
		return // a new row: its first Save creates version 1 (O1)
	}
	back, err := Restore(want)
	if err != nil {
		t.Fatalf("a reachable row does not restore: %v (%+v)", err, want)
	}
	if got := back.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Restore(Snapshot) = %+v, want %+v", got, want)
	}
}

func (h *vmHarness) states() []string {
	out := []string{string(h.m.state)}
	if h.m.state == StateCancelled && h.m.bookedOn != "" {
		out = append(out, "cancelled-with-booking")
	}
	if h.m.state == StateFailed && h.m.failedOn == "" {
		out = append(out, "legacy-failed")
	}
	if h.m.state == StateReleased && h.m.facts.DepartureID == "" {
		out = append(out, "reassigned")
	}
	if h.m.stored > 0 {
		out = append(out, "saved")
	}
	return out
}

func runVolumeModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		v, err := Unknown("as-1")
		if err != nil {
			t.Fatalf("Unknown: %v", err)
		}
		h := &vmHarness{v: v, m: vmModel{state: StateUnknown, trackings: []string{}}, cov: cov}
		// warm-up through the same checked command: most later commands leave RELEASED for good, so
		// without it the RELEASED-only rules (reassign, an older release) are rare at 100 checks
		for range rapid.IntRange(0, 3).Draw(t, "warmup") {
			h.release(t)
			h.check(t)
		}
		cov.repeat(t, map[string]func(*rapid.T){
			"release": h.release, "release2": h.release, "reassign": h.reassign, "reassign2": h.reassign, "cancel": h.cancel, "lock": h.lock, "book": h.book,
			"rebook": h.rebook, "rebook2": h.rebook, "fail": h.fail, "addTracking": h.addTracking, "removeTracking": h.removeTracking,
			"save": h.save, "legacy": h.legacy,
		}, h.check, h.states)
	})
}

// TestExpectedVolumeModelProp drives one expected-volume row through random order-sourcing and
// shipping events, bookings, rebookings, failures, repository save/reload round trips and
// pre-ADR-0017 FAILED rows, including the commands that are illegal or ignored in the state,
// against an independent model of the facts, booking, failure record, labels and version: every
// return value, error (errors.Is), event (exact value), getter and the snapshot are compared after
// each step, and every versioned row restores to itself.
func TestExpectedVolumeModelProp(t *testing.T) {
	runVolumeModel(t, nil)
}

// TestExpectedVolumeModelPropCoverage runs the same harness, pooling three runs at rapid's default
// 100 checks, and fails unless every action, outcome and non-initial state was reached.
func TestExpectedVolumeModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	for range 3 {
		runVolumeModel(t, cov)
	}
	cov.require(t, []string{
		"ok:release", "err:release:facts", "err:release:no", "ok:release:ignored-state", "ok:release:ignored-older",
		"ok:reassign", "err:reassign:id", "ok:reassign:ignored", "ok:cancel", "ok:cancel:again",
		"ok:lock", "err:lock:facts", "ok:lock:no-booking", "ok:book", "err:book:state", "err:book:id",
		"ok:rebook:BOOKED", "ok:rebook:FAILED", "ok:rebook:RELEASED", "ok:rebook:UNKNOWN", "err:rebook:cancelled", "err:rebook:wrong-from", "err:rebook:ids",
		"ok:fail", "err:fail:state", "err:fail:args", "ok:track", "ok:track:again", "err:track:invalid", "ok:untrack", "ok:untrack:unknown",
		"ok:save", "ok:legacy",
	}, []string{
		string(StateReleased), string(StateBooked), string(StateFailed), string(StateCancelled),
		"cancelled-with-booking", "legacy-failed", "reassigned", "saved",
	})
	t.Logf("outcomes %v states %v", cov.actions, cov.states)
}

// TestAddTrackingRespectsTheBound: a row never keeps more than MaxTrackingNumbers numbers and the
// refusal past the bound is a validation error that changes nothing. (A plain loop, not rapid: the
// bound is one fixed number and 1000 inserts per generated case would only slow `make prop`.)
func TestAddTrackingRespectsTheBound(t *testing.T) {
	v, err := Unknown("as-1")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxTrackingNumbers+3; i++ {
		got, err := v.AddTracking(fmt.Sprintf("T%d", i))
		if i < MaxTrackingNumbers {
			if !got || err != nil {
				t.Fatalf("number %d refused: %v", i, err)
			}
			continue
		}
		if got || !errors.Is(err, shared.ErrValidation) {
			t.Fatalf("number %d past the bound: got=%v err=%v", i, got, err)
		}
	}
	if n := len(v.TrackingNumbers()); n != MaxTrackingNumbers {
		t.Fatalf("kept %d numbers, want %d", n, MaxTrackingNumbers)
	}
}
