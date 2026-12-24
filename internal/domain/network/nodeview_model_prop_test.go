package network

import (
	"errors"
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// nmModel is the oracle of one NodeView (ADR 0002 A7, A10, A11; ADR 0003): what node-topology
// announced, the status, the activation count and the revision of the stored profile (0 = none).
type nmModel struct {
	typ        NodeType
	op         Operator
	tz         string
	status     Status
	generation int
	profile    *Profile
}

type nmHarness struct {
	n   NodeView
	m   nmModel
	cov *modelCoverage
}

func nmProfile(rev int) Profile {
	return Profile{
		Revision: rev, Timezone: "America/Sao_Paulo", Hours: map[string]Hours{"monday": {Start: "06:00", End: "22:00"}},
		Holidays: []string{"2026-12-25"}, Cutoffs: []Cutoff{{LocalTime: "18:00", Days: []string{"monday"}, MaxOrders: 10}},
		Cap: ThroughputCap{Value: 10, TimeUnit: CapHour},
	}
}

func (h *nmHarness) storedRev() int {
	if h.m.profile == nil {
		return 0
	}
	return h.m.profile.Revision
}

func (h *nmHarness) register(t *rapid.T) {
	typ := rapid.SampledFrom([]NodeType{FulfillmentCenter, FulfillmentCenter, SortationCenter, AirHub, ReturnsCenter, InboundCrossDock, DeliveryStation, "", "DEPOT"}).Draw(t, "type")
	op := rapid.SampledFrom([]Operator{OperatorVendor, OperatorVendor, OperatorNetwork, "", "PARTNER"}).Draw(t, "operator")
	tz := rapid.SampledFrom([]string{"UTC", "America/Sao_Paulo", ""}).Draw(t, "tz")
	err := h.n.ApplyRegistered(typ, op, tz)
	known := map[NodeType]bool{FulfillmentCenter: true, SortationCenter: true, AirHub: true, ReturnsCenter: true, InboundCrossDock: true, DeliveryStation: true}
	if !known[typ] || (op != OperatorVendor && op != OperatorNetwork) {
		if !errors.Is(err, shared.ErrValidation) {
			t.Fatalf("ApplyRegistered(%q, %q): err = %v, want a validation error", typ, op, err)
		}
		h.cov.ran("err:register")
		return
	}
	if err != nil {
		t.Fatalf("ApplyRegistered(%q, %q): %v", typ, op, err)
	}
	h.m.typ, h.m.op, h.m.tz = typ, op, tz
	h.cov.ran("ok:register")
}

// profile declares a profile whose revision sits around the stored one, valid or with exactly one
// broken value (revision 0 or past int32, an unknown zone, weekday, clock, holiday or cap).
func (h *nmHarness) profile(t *rapid.T) {
	r := h.storedRev()
	p := nmProfile(rapid.SampledFrom([]int{r - 1, r, r + 1, r + 1, r + 2, 1}).Draw(t, "revision"))
	fault := nmBreak(t, &p)
	invalid := fault <= 5 || p.Revision < 1
	applied, err := h.n.ApplyProfile(p)
	switch {
	case invalid:
		if applied || !errors.Is(err, shared.ErrValidation) {
			t.Fatalf("invalid profile (fault %d): applied=%v err=%v", fault, applied, err)
		}
		h.cov.ran("err:profile")
	case h.m.profile != nil && p.Revision <= r:
		if applied || err != nil {
			t.Fatalf("stale revision %d over %d: applied=%v err=%v", p.Revision, r, applied, err)
		}
		h.cov.ran("ok:profile:stale")
	default:
		if !applied || err != nil {
			t.Fatalf("newer revision %d over %d: applied=%v err=%v", p.Revision, r, applied, err)
		}
		h.m.profile = &p
		h.cov.ran("ok:profile")
	}
}

// nmBreak breaks at most one value of the profile and returns which (0 to 5; above 5 = none).
func nmBreak(t *rapid.T, p *Profile) int {
	fault := rapid.IntRange(0, 13).Draw(t, "fault")
	switch fault {
	case 0:
		p.Revision = rapid.SampledFrom([]int{0, shared.MaxInt32 + 1}).Draw(t, "badRevision")
	case 1:
		p.Timezone = rapid.SampledFrom([]string{"", "Mars/Base"}).Draw(t, "badZone")
	case 2:
		p.Hours = map[string]Hours{"funday": {Start: "06:00", End: "22:00"}}
	case 3:
		p.Hours = map[string]Hours{"monday": {Start: "6:00", End: "22:00"}}
	case 4:
		p.Holidays = []string{"2026-02-30"}
	case 5:
		p.Cap.Value = 0
	}
	return fault
}

// status runs one status event; changed is what the model predicts.
func (h *nmHarness) status(t *rapid.T, label string, got, want bool, to Status) {
	if got != want {
		t.Fatalf("%s from %s returned %v, want %v", label, h.m.status, got, want)
	}
	if !want {
		h.cov.ran("ok:" + label + ":unchanged")
		return
	}
	h.m.status = to
	h.cov.ran("ok:" + label)
}

func (h *nmHarness) activate(t *rapid.T) {
	want := h.m.status != StatusActive && h.m.status != StatusRetired
	got := h.n.ApplyActivated()
	if want {
		h.m.generation++
	}
	h.status(t, "activate", got, want, StatusActive)
}

func (h *nmHarness) suspend(t *rapid.T) {
	want := h.m.status != StatusSuspended && h.m.status != StatusRetired
	h.status(t, "suspend", h.n.ApplySuspended(), want, StatusSuspended)
}

func (h *nmHarness) retire(t *rapid.T) {
	if rapid.IntRange(0, 3).Draw(t, "retireGate") > 0 {
		return // RETIRED is absorbing: run it one time in four
	}
	h.status(t, "retire", h.n.ApplyRetired(), h.m.status != StatusRetired, StatusRetired)
}

// check is the invariant action: the view equals the model, the generation only counts real
// activations, and the node is pickup-eligible exactly when it is an ACTIVE vendor fulfillment
// center with a profile.
func (h *nmHarness) check(t *rapid.T) {
	want := NodeView{ID: "n-1", Type: h.m.typ, Operator: h.m.op, Timezone: h.m.tz, Status: h.m.status, Generation: h.m.generation, Profile: h.m.profile}
	if !reflect.DeepEqual(h.n, want) {
		t.Fatalf("view %+v, model %+v", h.n, want)
	}
	eligible := h.m.typ == FulfillmentCenter && h.m.op == OperatorVendor && h.m.status == StatusActive && h.m.profile != nil
	if h.n.PickupEligible() != eligible {
		t.Fatalf("PickupEligible = %v, model %v (%+v)", h.n.PickupEligible(), eligible, want)
	}
}

func (h *nmHarness) states() []string {
	out := []string{string(h.m.status)}
	if h.n.PickupEligible() {
		out = append(out, "eligible")
	}
	if h.m.generation > 1 {
		out = append(out, "reactivated")
	}
	return out
}

func runNodeViewModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := &nmHarness{n: NewNodeView("n-1"), m: nmModel{status: StatusProposed}, cov: cov}
		cov.repeat(t, map[string]func(*rapid.T){
			"register": h.register, "profile": h.profile, "activate": h.activate, "suspend": h.suspend, "retire": h.retire,
		}, h.check, h.states)
	})
}

// TestNodeViewModelProp drives a NodeView through random node-topology events (registration with
// known and unknown types and operators, profiles around the stored revision with valid and broken
// values, activation, suspension and retirement in any order and repeated) against an independent
// model: every return value and error, the whole view and pickup eligibility are compared after
// each event; a repeated or stale event changes nothing.
func TestNodeViewModelProp(t *testing.T) {
	runNodeViewModel(t, nil)
}

// TestNodeViewModelPropCoverage runs the same harness, pooling three runs at rapid's default 100
// checks, and fails unless every outcome and every non-initial status was reached.
func TestNodeViewModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	for range 3 {
		runNodeViewModel(t, cov)
	}
	cov.require(t, []string{
		"ok:register", "err:register", "ok:profile", "ok:profile:stale", "err:profile",
		"ok:activate", "ok:activate:unchanged", "ok:suspend", "ok:suspend:unchanged", "ok:retire", "ok:retire:unchanged",
	}, []string{string(StatusActive), string(StatusSuspended), string(StatusRetired), "eligible", "reactivated"})
	t.Logf("outcomes %v states %v", cov.actions, cov.states)
}

// TestLaneViewPropOpenThenClose: NewLaneView accepts exactly a non-empty id, origin and
// destination, a GROUND or AIR mode and a transit of 1..MaxInt32 minutes and builds an OPEN view of
// those values; closing it reports true once and false on every repeat (a redelivered LaneClosed).
func TestLaneViewPropOpenThenClose(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		id := rapid.SampledFrom([]string{"lane-1", ""}).Draw(t, "id")
		origin := rapid.SampledFrom([]string{"n-a", ""}).Draw(t, "origin")
		dest := rapid.SampledFrom([]string{"n-b", ""}).Draw(t, "dest")
		mode := rapid.SampledFrom([]Mode{ModeGround, ModeAir, "SEA", ""}).Draw(t, "mode")
		transit := rapid.SampledFrom([]int{-1, 0, 1, 2, 120, shared.MaxInt32, shared.MaxInt32 + 1}).Draw(t, "transit")
		l, err := NewLaneView(id, origin, dest, mode, transit)
		valid := id != "" && origin != "" && dest != "" && (mode == ModeGround || mode == ModeAir) && transit >= 1 && transit <= shared.MaxInt32
		if !valid {
			if !errors.Is(err, shared.ErrValidation) || l != (LaneView{}) {
				t.Fatalf("NewLaneView(%q, %q, %q, %q, %d) = %+v, %v; want a validation error", id, origin, dest, mode, transit, l, err)
			}
			return
		}
		want := LaneView{ID: id, Origin: origin, Destination: dest, Mode: mode, TransitMinutes: transit, Open: true}
		if err != nil || l != want {
			t.Fatalf("NewLaneView = %+v, %v; want %+v", l, err, want)
		}
		for i := range rapid.IntRange(1, 3).Draw(t, "closes") {
			if got := l.ApplyClosed(); got != (i == 0) || l.Open {
				t.Fatalf("close #%d returned %v, open=%v", i+1, got, l.Open)
			}
		}
	})
}
