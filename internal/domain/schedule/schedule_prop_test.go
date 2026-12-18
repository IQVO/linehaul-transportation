package schedule

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

func propClock(minutes int) string { return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60) }

func drawSlot(t *rapid.T, label string) Slot {
	// quarter-hour grid, plus a one-minute jitter, so that touching and overlapping windows are common
	// and an off-by-one-minute comparison is visible
	q := func(name string) int {
		return rapid.IntRange(0, 8).Draw(t, label+name)*15 + rapid.IntRange(0, 1).Draw(t, label+name+"J")
	}
	return Slot{
		Day:    time.Weekday(rapid.IntRange(0, 2).Draw(t, label+"day")),
		Cutoff: propClock(q("c")), Departs: propClock(q("d")), Arrives: propClock(q("a")),
		CapacityPackages: rapid.IntRange(1, 50).Draw(t, label+"cap"),
	}
}

func propMinutes(clock string) int { m, _ := network.ParseClock(clock); return m }

// propSlotFaults compares the slots directly: whether any slot has its cutoff after its departure,
// and whether any two slots of one weekday have intersecting [cutoff, departs] windows (touching
// counts). This is not the sort-and-scan the code uses.
func propSlotFaults(slots []Slot) (badOrder, overlap bool) {
	for i, a := range slots {
		badOrder = badOrder || propMinutes(a.Cutoff) > propMinutes(a.Departs)
		for _, b := range slots[:i] {
			lo, hi := max(propMinutes(a.Cutoff), propMinutes(b.Cutoff)), min(propMinutes(a.Departs), propMinutes(b.Departs))
			overlap = overlap || (a.Day == b.Day && lo <= hi)
		}
	}
	return badOrder, overlap
}

// TestDefinePropSlotRules: Define accepts a slot list exactly when every slot has cutoff <= departs
// and no two slots of the same weekday have intersecting windows; an accepted schedule restores
// from its snapshot.
func TestDefinePropSlotRules(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 6).Draw(t, "n")
		slots := make([]Slot, n)
		for i := range slots {
			slots[i] = drawSlot(t, fmt.Sprintf("s%d", i))
		}
		badOrder, overlap := propSlotFaults(slots)
		s, err := Define("lane-1", slots)
		switch {
		case badOrder:
			if !errors.Is(err, departure.ErrInvalidDepartureTimes) {
				t.Fatalf("cutoff after departure: err = %v", err)
			}
		case overlap:
			if !errors.Is(err, ErrOverlappingSlots) {
				t.Fatalf("overlapping slots: err = %v", err)
			}
		default:
			if err != nil {
				t.Fatalf("a valid slot list was refused: %v (%+v)", err, slots)
			}
			if back, rerr := Restore(s.Snapshot()); rerr != nil || len(back.Slots()) != n || back.Version() != 1 {
				t.Fatalf("restore of a defined schedule: %v", rerr)
			}
			return
		}
		if s != nil {
			t.Fatal("a refused Define returned a schedule")
		}
	})
}

func drawProfile(t *rapid.T, zones []string) network.Profile {
	days := []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}
	hours := map[string]network.Hours{}
	for _, d := range days {
		if rapid.Bool().Draw(t, "open-"+d) {
			start := rapid.IntRange(0, 12).Draw(t, "start-"+d) * 60
			hours[d] = network.Hours{Start: propClock(start), End: propClock(start + rapid.IntRange(1, 11).Draw(t, "len-"+d)*60)}
		}
	}
	p := network.Profile{
		Revision: 1, Timezone: rapid.SampledFrom(zones).Draw(t, "tz"),
		Hours: hours,
		Cap:   network.ThroughputCap{Value: rapid.IntRange(1, 60).Draw(t, "capValue"), TimeUnit: rapid.SampledFrom([]string{network.CapHour, network.CapDay}).Draw(t, "capUnit")},
	}
	for i := range rapid.IntRange(0, 3).Draw(t, "cutoffs") {
		c := network.Cutoff{LocalTime: propClock(rapid.IntRange(0, 23).Draw(t, fmt.Sprintf("ch%d", i))*60 + rapid.SampledFrom([]int{0, 30}).Draw(t, fmt.Sprintf("cm%d", i))), MaxOrders: rapid.IntRange(0, 20).Draw(t, fmt.Sprintf("max%d", i))}
		if rapid.Bool().Draw(t, fmt.Sprintf("restrict%d", i)) {
			c.Days = rapid.SliceOfNDistinct(rapid.SampledFrom(days), 1, 3, func(s string) string { return s }).Draw(t, fmt.Sprintf("days%d", i))
		}
		p.Cutoffs = append(p.Cutoffs, c)
	}
	base := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)
	for range rapid.IntRange(0, 4).Draw(t, "holidays") {
		p.Holidays = append(p.Holidays, base.AddDate(0, 0, rapid.IntRange(-1, 15).Draw(t, "holiday")).Format(time.DateOnly))
	}
	return p
}

// TestPlanPickupsPropEverySpecIsLegal: for any valid node profile, every planned pickup is a legal
// departure (departure.Schedule accepts it), leaves at its cutoff on an operating, non-holiday day
// the cutoff applies to, lies after now and inside the horizon, has a unique id and a capacity in
// 1..MaxInt32 that respects the cutoff's maxOrders, and the count equals an independent
// enumeration of (day, cutoff) pairs.
func TestPlanPickupsPropEverySpecIsLegal(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := drawProfile(t, []string{"UTC", "America/Sao_Paulo", "Asia/Kolkata", "Asia/Tokyo"})
		if err := p.Validate(); err != nil {
			t.Fatalf("generated profile is invalid: %v", err)
		}
		ppo := rapid.IntRange(1, 5).Draw(t, "packagesPerOrder")
		transit := rapid.IntRange(1, 600).Draw(t, "transitMinutes")
		now := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC).Add(time.Duration(rapid.IntRange(0, 72*60).Draw(t, "nowMin")) * time.Minute)
		in := PickupInput{
			Node: vendorNode(p), Lane: network.LaneView{ID: "lane-1", Origin: "n-fc", Destination: "n-b", Mode: network.ModeGround, TransitMinutes: transit, Open: true},
			DestinationType: network.SortationCenter, PackagesPerOrder: ppo,
		}
		specs, err := PlanPickups(in, now)
		if err != nil {
			t.Fatalf("PlanPickups: %v", err)
		}
		loc, _ := time.LoadLocation(p.Timezone)
		ids := map[departure.ID]bool{}
		for _, s := range specs {
			propCheckPickup(t, s, in, p, now, loc)
			if ids[s.ID] {
				t.Fatalf("duplicate departure id %s", s.ID)
			}
			ids[s.ID] = true
		}
		if want := propExpectedPickups(p, now, loc); len(specs) != want {
			t.Fatalf("%d specs, want %d", len(specs), want)
		}
	})
}

func propCheckPickup(t *rapid.T, s departure.Spec, in PickupInput, p network.Profile, now time.Time, loc *time.Location) {
	if _, _, err := departure.Schedule(s, true, now); err != nil {
		t.Fatalf("spec %+v is not a legal departure: %v", s, err)
	}
	local := s.CutoffAt.In(loc)
	_, _, open := p.OperatingHours(local.Weekday())
	if s.Kind != departure.KindPickup || !s.CutoffAt.After(now) || !s.DepartsAt.Equal(s.CutoffAt) ||
		!s.ArrivesAt.Equal(s.CutoffAt.Add(time.Duration(in.Lane.TransitMinutes)*time.Minute)) || !open || p.IsHoliday(local) {
		t.Fatalf("spec breaks the pickup rules (open=%v holiday=%v): %+v", open, p.IsHoliday(local), s)
	}
	if s.CapacityPackages < 1 || s.CapacityPackages > shared.MaxInt32 {
		t.Fatalf("capacity %d out of range", s.CapacityPackages)
	}
	matched, bound := propCutoffBound(p, local, in.PackagesPerOrder)
	if !matched || s.CapacityPackages > bound {
		t.Fatalf("spec at %s matches no declared cutoff (matched=%v) or exceeds its bound %d: %+v", local, matched, bound, s)
	}
}

// propCutoffBound says whether a cutoff declared for that weekday has the local clock, and the
// largest capacity those cutoffs allow (their maxOrders times packagesPerOrder; unbounded when one
// has no maxOrders).
func propCutoffBound(p network.Profile, local time.Time, packagesPerOrder int) (matched bool, bound int) {
	for _, c := range p.Cutoffs {
		if c.LocalTime != local.Format("15:04") || !c.AppliesOn(local.Weekday()) {
			continue
		}
		matched = true
		if c.MaxOrders > 0 {
			bound = max(bound, c.MaxOrders*packagesPerOrder)
		} else {
			bound = shared.MaxInt32
		}
	}
	return matched, bound
}

// propExpectedPickups counts the distinct (local date, cutoff clock) pairs inside the horizon that
// are on an operating, non-holiday day the cutoff applies to and lie after now.
func propExpectedPickups(p network.Profile, now time.Time, loc *time.Location) int {
	type key struct {
		day   string
		clock string
	}
	seen := map[key]bool{}
	start := now.In(loc)
	for i := range HorizonDays {
		day := start.AddDate(0, 0, i)
		if _, _, open := p.OperatingHours(day.Weekday()); !open || p.IsHoliday(day) {
			continue
		}
		for _, c := range p.Cutoffs {
			m, _ := network.ParseClock(c.LocalTime)
			at := time.Date(day.Year(), day.Month(), day.Day(), m/60, m%60, 0, 0, loc)
			if c.AppliesOn(day.Weekday()) && at.After(now) {
				seen[key{day.Format(time.DateOnly), c.LocalTime}] = true
			}
		}
	}
	return len(seen)
}

// TestPlanLanePropEverySpecIsLegal: every departure planned from a random weekly template is a
// legal departure in the future that belongs to a template slot, arrives after it departs
// (whatever the two zones), and a retired schedule or a vendor fulfillment-center origin plans none.
func TestPlanLanePropEverySpecIsLegal(t *testing.T) {
	zones := []string{"UTC", "America/Sao_Paulo", "Asia/Kolkata", "Asia/Tokyo"}
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 4).Draw(t, "n")
		var slots []Slot
		for i := range n {
			slots = append(slots, drawSlot(t, fmt.Sprintf("s%d", i)))
		}
		s, err := Define("lane-1", slots)
		if err != nil {
			t.Skip("generated slots overlap")
		}
		origin := scNode("n-a", rapid.SampledFrom(zones).Draw(t, "originZone"))
		dest := scNode("n-b", rapid.SampledFrom(zones).Draw(t, "destZone"))
		now := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC).Add(time.Duration(rapid.IntRange(0, 72*60).Draw(t, "nowMin")) * time.Minute)
		specs, err := PlanLane(s, groundLane(), origin, dest, now)
		if err != nil {
			t.Fatalf("PlanLane: %v", err)
		}
		oloc, _ := time.LoadLocation(origin.Timezone)
		for _, sp := range specs {
			propCheckLaneSpec(t, sp, slots, now, oloc)
		}
		if err := s.Retire(); err != nil {
			t.Fatal(err)
		}
		if got, err := PlanLane(s, groundLane(), origin, dest, now); err != nil || len(got) != 0 {
			t.Fatalf("a retired schedule planned %d departures (err %v)", len(got), err)
		}
	})
}

func propCheckLaneSpec(t *rapid.T, sp departure.Spec, slots []Slot, now time.Time, oloc *time.Location) {
	if _, _, err := departure.Schedule(sp, true, now); err != nil {
		t.Fatalf("spec %+v is not a legal departure: %v", sp, err)
	}
	if !sp.CutoffAt.After(now) || !sp.ArrivesAt.After(sp.DepartsAt) || sp.CapacityPackages < 1 {
		t.Fatalf("spec breaks the plan rules: %+v", sp)
	}
	if local := sp.CutoffAt.In(oloc); !propHasSlot(slots, local) {
		t.Fatalf("spec at %s matches no template slot", local)
	}
}

func propHasSlot(slots []Slot, local time.Time) bool {
	for _, sl := range slots {
		if sl.Day == local.Weekday() && sl.Cutoff == local.Format("15:04") {
			return true
		}
	}
	return false
}

// TestPlanPickupsPropDSTZonesStayLegal: in zones that change their clocks (a spring-forward gap
// swallows some local cutoffs, a fall-back hour repeats others; Lord Howe moves by 30 minutes),
// every planned pickup is still a legal departure after now, arrives exactly the lane transit after
// it leaves, and no id repeats. The local-clock checks of the fixed-offset property do not apply
// here: a cutoff inside the gap lands an hour later.
func TestPlanPickupsPropDSTZonesStayLegal(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := drawProfile(t, []string{"America/New_York", "Europe/London", "Australia/Lord_Howe", "America/Santiago"})
		transit := rapid.IntRange(1, 600).Draw(t, "transitMinutes")
		// around the 2026 transitions in those zones (March/April and October/November)
		start := rapid.SampledFrom([]time.Time{
			time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 25, 0, 0, 0, 0, time.UTC),
			time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC),
			time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		}).Draw(t, "start")
		now := start.Add(time.Duration(rapid.IntRange(0, 72*60).Draw(t, "nowMin")) * time.Minute)
		in := PickupInput{
			Node: vendorNode(p), Lane: network.LaneView{ID: "lane-1", Origin: "n-fc", Destination: "n-b", Mode: network.ModeGround, TransitMinutes: transit, Open: true},
			DestinationType: network.SortationCenter, PackagesPerOrder: 1,
		}
		specs, err := PlanPickups(in, now)
		if err != nil {
			t.Fatalf("PlanPickups: %v", err)
		}
		ids := map[departure.ID]bool{}
		for _, s := range specs {
			if _, _, err := departure.Schedule(s, true, now); err != nil {
				t.Fatalf("spec %+v is not a legal departure: %v", s, err)
			}
			if !s.CutoffAt.After(now) || !s.ArrivesAt.Equal(s.CutoffAt.Add(time.Duration(transit)*time.Minute)) || ids[s.ID] {
				t.Fatalf("spec breaks the pickup rules (or repeats an id): %+v", s)
			}
			ids[s.ID] = true
		}
	})
}
