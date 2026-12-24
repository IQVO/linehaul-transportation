package schedule

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// smClock is the strict "HH:mm" reading of a wall clock for the model: two digits, a colon, two
// digits, hour 00-23 and minute 00-59. It is written out here, not taken from network.ParseClock.
func smClock(s string) (int, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	for _, i := range []int{0, 1, 3, 4} {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	h, m := int(s[0]-'0')*10+int(s[1]-'0'), int(s[3]-'0')*10+int(s[4]-'0')
	if h > 23 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// smSlotErr is the model's verdict on one slot, in the documented order: the weekday, the
// capacity 1..MaxInt32, the three clocks, cutoff <= departs.
func smSlotErr(s Slot) error {
	c, ok1 := smClock(s.Cutoff)
	d, ok2 := smClock(s.Departs)
	_, ok3 := smClock(s.Arrives)
	switch {
	case s.Day < time.Sunday || s.Day > time.Saturday, s.CapacityPackages < 1 || s.CapacityPackages > shared.MaxInt32, !ok1 || !ok2 || !ok3:
		return shared.ErrValidation
	case c > d:
		return departure.ErrInvalidDepartureTimes
	}
	return nil
}

// smVerdict is the model's verdict on a slot list: 1 to MaxSlots slots, every slot in order, then
// no two slots of one weekday with intersecting [cutoff, departs] windows (touching counts), found
// by comparing every pair (the code sorts and scans).
func smVerdict(slots []Slot) error {
	if len(slots) < 1 || len(slots) > MaxSlots {
		return shared.ErrValidation
	}
	for _, s := range slots {
		if err := smSlotErr(s); err != nil {
			return err
		}
	}
	for i, a := range slots {
		ac, _ := smClock(a.Cutoff)
		ad, _ := smClock(a.Departs)
		for _, b := range slots[:i] {
			bc, _ := smClock(b.Cutoff)
			bd, _ := smClock(b.Departs)
			if a.Day == b.Day && max(ac, bc) <= min(ad, bd) {
				return ErrOverlappingSlots
			}
		}
	}
	return nil
}

func smHHMM(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// smDrawSlots draws the next slot list: a valid one built by construction (each slot owns one hour
// of one of three weekdays, so windows never meet), then in half the draws exactly one fault from
// an enum (the label says which), or a legal slot one minute after another one's departure.
func smDrawSlots(t *rapid.T) ([]Slot, string) {
	type cell struct{ day, hour int }
	cells := rapid.SliceOfNDistinct(rapid.Custom(func(t *rapid.T) cell {
		return cell{rapid.IntRange(0, 2).Draw(t, "day"), rapid.IntRange(0, 22).Draw(t, "hour")}
	}), 1, 5, func(c cell) cell { return c }).Draw(t, "cells")
	slots := make([]Slot, len(cells))
	for i, c := range cells {
		cut := c.hour*60 + rapid.IntRange(0, 15).Draw(t, "cutMin")
		dep := cut + rapid.SampledFrom([]int{0, 1, 30}).Draw(t, "depMin")
		slots[i] = Slot{Day: time.Weekday(c.day), Cutoff: smHHMM(cut), Departs: smHHMM(dep), Arrives: smHHMM(rapid.IntRange(0, 1439).Draw(t, "arr")),
			CapacityPackages: rapid.SampledFrom([]int{1, 2, 40, shared.MaxInt32}).Draw(t, "cap")}
	}
	if rapid.Bool().Draw(t, "clean") {
		return slots, "valid"
	}
	return smFault(t, slots)
}

func smFault(t *rapid.T, slots []Slot) ([]Slot, string) {
	i := rapid.IntRange(0, len(slots)-1).Draw(t, "faultSlot")
	s := &slots[i]
	cut, _ := smClock(s.Cutoff)
	dep, _ := smClock(s.Departs)
	switch rapid.IntRange(0, 9).Draw(t, "fault") {
	case 0:
		return nil, "empty"
	case 1:
		many := make([]Slot, MaxSlots+1)
		for k := range many {
			many[k] = Slot{Day: time.Weekday(k % 7), Cutoff: smHHMM(k / 7 * 60), Departs: smHHMM(k/7*60 + 1), Arrives: "23:59", CapacityPackages: 1}
		}
		return many, "too-many"
	case 2:
		s.Day = rapid.SampledFrom([]time.Weekday{-1, 7}).Draw(t, "badDay")
	case 3:
		s.CapacityPackages = rapid.SampledFrom([]int{0, -1, shared.MaxInt32 + 1}).Draw(t, "badCap")
	case 4:
		*rapid.SampledFrom([]*string{&s.Cutoff, &s.Departs, &s.Arrives}).Draw(t, "clockField") = rapid.SampledFrom([]string{"24:00", "7:00", "07:60", "07-00", ""}).Draw(t, "badClock")
	case 5:
		s.Cutoff, s.Departs = smHHMM(dep+1), smHHMM(dep)
	case 6:
		return append(slots, Slot{Day: s.Day, Cutoff: smHHMM(dep), Departs: smHHMM(dep + 5), Arrives: "23:00", CapacityPackages: 1}), "touching"
	case 7:
		return append(slots, Slot{Day: s.Day, Cutoff: smHHMM(cut), Departs: smHHMM(dep), Arrives: "23:00", CapacityPackages: 1}), "duplicate"
	case 8:
		return append(slots, Slot{Day: s.Day, Cutoff: smHHMM(dep + 1), Departs: smHHMM(dep + 10), Arrives: "23:00", CapacityPackages: 1}), "adjacent"
	default:
		return slots, "valid"
	}
	return slots, "slot"
}

// smHarness drives one LaneSchedule against the model: the state, a copy of the accepted slots and
// the version.
type smHarness struct {
	s       *LaneSchedule
	state   State
	slots   []Slot
	version int64
	cov     *modelCoverage
}

func (h *smHarness) redefine(t *rapid.T) {
	slots, kind := smDrawSlots(t)
	want := smVerdict(slots)
	label := "redefine:" + kind
	if h.state != StateActive {
		want, label = shared.ErrIllegalTransition, "redefine:state"
	}
	err := h.s.Redefine(slots)
	if want != nil {
		if !errors.Is(err, want) {
			t.Fatalf("%s: err = %v, want %v (%+v)", label, err, want, slots)
		}
		h.cov.ran("err:" + label)
		return
	}
	if err != nil {
		t.Fatalf("%s: a legal slot list was refused: %v (%+v)", label, err, slots)
	}
	h.slots = append([]Slot(nil), slots...)
	h.version++
	if len(slots) > 0 {
		slots[0].CapacityPackages = -7 // the caller's slice is not kept
	}
	h.cov.ran("ok:" + label)
}

func (h *smHarness) retire(t *rapid.T) {
	if rapid.IntRange(0, 5).Draw(t, "retireGate") > 0 {
		return // Retire ends the lifecycle: run it one time in six
	}
	err := h.s.Retire()
	if h.state != StateActive {
		if !errors.Is(err, shared.ErrIllegalTransition) {
			t.Fatalf("Retire of a %s schedule: err = %v", h.state, err)
		}
		h.cov.ran("err:retire:state")
		return
	}
	if err != nil {
		t.Fatalf("Retire: %v", err)
	}
	h.state = StateRetired
	h.version++
	h.cov.ran("ok:retire")
}

// check is the invariant action: the getters and the snapshot equal the model, they are copies, and
// Restore(Snapshot) gives the same schedule back.
func (h *smHarness) check(t *rapid.T) {
	want := Snapshot{LaneID: "lane-1", State: h.state, Slots: h.slots, Version: h.version}
	got := h.s.Snapshot()
	if h.s.LaneID() != "lane-1" || h.s.State() != h.state || h.s.Version() != h.version || !reflect.DeepEqual(h.s.Slots(), h.slots) || !reflect.DeepEqual(got, want) {
		t.Fatalf("schedule %+v, model %+v", got, want)
	}
	got.Slots[0].Day = 9
	h.s.Slots()[0].Cutoff = "99:99"
	back, err := Restore(want)
	if err != nil {
		t.Fatalf("a reachable schedule does not restore: %v (%+v)", err, want)
	}
	if !reflect.DeepEqual(back.Snapshot(), want) || !reflect.DeepEqual(h.s.Snapshot(), want) {
		t.Fatalf("Restore(Snapshot) = %+v, want %+v (or a copy leaked)", back.Snapshot(), want)
	}
}

func runScheduleModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		var s *LaneSchedule
		for s == nil {
			slots, kind := smDrawSlots(t)
			want := smVerdict(slots)
			got, err := Define("lane-1", slots)
			if !errors.Is(err, want) || (want == nil) != (got != nil) {
				t.Fatalf("Define(%s) = %v, %v; want %v (%+v)", kind, got, err, want, slots)
			}
			cov.ran(fmt.Sprintf("define:%s:%v", kind, want == nil))
			s = got
		}
		if _, err := Define("bad id", s.Slots()); !errors.Is(err, shared.ErrValidation) {
			t.Fatalf("Define with an invalid lane id: err = %v", err)
		}
		h := &smHarness{s: s, state: StateActive, slots: s.Slots(), version: 1, cov: cov}
		cov.repeat(t, map[string]func(*rapid.T){"redefine": h.redefine, "redefine2": h.redefine, "retire": h.retire}, h.check,
			func() []string { return []string{string(h.state), fmt.Sprintf("v>1:%v", h.version > 1)} })
	})
}

// TestLaneScheduleModelProp drives a LaneSchedule from DefineLaneSchedule through repeated
// redefinitions (valid lists and lists with exactly one fault: no slots, too many, a bad weekday,
// capacity or clock, cutoff after departure, a touching, duplicate or one-minute-later slot) and
// RetireLaneSchedule, including both commands on a RETIRED schedule, against a model with its own
// verdict on a slot list: every error (errors.Is), getter, snapshot (a copy), the caller's slice
// not being kept, and Restore(Snapshot) are checked after each step.
func TestLaneScheduleModelProp(t *testing.T) {
	runScheduleModel(t, nil)
}

// TestLaneScheduleModelPropCoverage runs the same harness, pooling three runs at rapid's default 100
// checks, and fails unless every action, every refusal kind and the RETIRED state were reached.
func TestLaneScheduleModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	for range 3 {
		runScheduleModel(t, cov)
	}
	cov.require(t, []string{
		"ok:redefine:valid", "ok:redefine:adjacent", "err:redefine:empty", "err:redefine:too-many", "err:redefine:slot",
		"err:redefine:touching", "err:redefine:duplicate", "err:redefine:state", "ok:retire", "err:retire:state",
		"define:valid:true", "define:slot:false",
	}, []string{string(StateRetired), "v>1:true"})
	t.Logf("outcomes %v states %v", cov.actions, cov.states)
}
