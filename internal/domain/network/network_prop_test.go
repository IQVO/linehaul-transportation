package network

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

var propClockForm = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)

// FuzzParseClock: ParseClock accepts exactly the strict "HH:mm" 24-hour form (checked against a
// regular expression, not against time.Parse), returns 0..1439 minutes, and formats back to the
// same text; it never panics.
func FuzzParseClock(f *testing.F) {
	for _, s := range []string{"00:00", "23:59", "24:00", "7:05", "07:5", "07:05 ", "+7:05", "07-05", "", "12:60", "٠٧:٠٥"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		m, ok := ParseClock(s)
		if ok != propClockForm.MatchString(s) {
			t.Fatalf("ParseClock(%q) ok=%v, the strict HH:mm form says %v", s, ok, !ok)
		}
		if !ok {
			return
		}
		if m < 0 || m > 1439 || fmt.Sprintf("%02d:%02d", m/60, m%60) != s {
			t.Fatalf("ParseClock(%q) = %d does not round trip", s, m)
		}
	})
}

// FuzzParseWeekday: any accepted name is a weekday name in any letter case, and its canonical
// name parses back to the same weekday; it never panics.
func FuzzParseWeekday(f *testing.F) {
	for _, s := range []string{"monday", "MONDAY", "Sunday", "", "mon", "saturdaY", "fridaı"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, ok := ParseWeekday(s)
		if !ok {
			return
		}
		if !strings.EqualFold(s, WeekdayName(d)) {
			t.Fatalf("ParseWeekday(%q) = %s", s, d)
		}
		if back, ok := ParseWeekday(WeekdayName(d)); !ok || back != d {
			t.Fatalf("canonical name of %s does not parse back", d)
		}
	})
}

// TestClockPropRoundTrip: every minute of the day formats and parses back, and the weekday names
// round trip in any case.
func TestClockPropRoundTrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		minutes := rapid.IntRange(0, 1439).Draw(t, "minutes")
		text := fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
		if got, ok := ParseClock(text); !ok || got != minutes {
			t.Fatalf("ParseClock(%q) = %d, %v, want %d", text, got, ok, minutes)
		}
		day := time.Weekday(rapid.IntRange(0, 6).Draw(t, "day"))
		name := WeekdayName(day)
		if rapid.Bool().Draw(t, "upper") {
			name = strings.ToUpper(name)
		}
		if got, ok := ParseWeekday(name); !ok || got != day {
			t.Fatalf("ParseWeekday(%q) = %v, %v, want %v", name, got, ok, day)
		}
	})
}

var propNodeTypes = map[string]NodeType{"sc-1": SortationCenter, "sc-2": SortationCenter, "ds-1": DeliveryStation, "ah-1": AirHub}

// propTypeOf answers "" for an unknown node, like the repository-backed lookup.
func propTypeOf(id string) NodeType { return propNodeTypes[id] }

// propRank is the destination rank of the documented ranking: sortation center, any other known
// type, unknown.
func propRank(l LaneView) int {
	switch propTypeOf(l.Destination) {
	case SortationCenter:
		return 0
	case "":
		return 2
	}
	return 1
}

func propBetter(a, b LaneView) bool {
	if propRank(a) != propRank(b) {
		return propRank(a) < propRank(b)
	}
	if a.TransitMinutes != b.TransitMinutes {
		return a.TransitMinutes < b.TransitMinutes
	}
	return a.ID < b.ID
}

func propLaneGen() *rapid.Generator[LaneView] {
	return rapid.Custom(func(t *rapid.T) LaneView {
		return LaneView{
			ID:             fmt.Sprintf("ln-%d", rapid.IntRange(0, 99).Draw(t, "id")),
			Origin:         rapid.SampledFrom([]string{"fc-1", "fc-2"}).Draw(t, "origin"),
			Destination:    rapid.SampledFrom([]string{"sc-1", "sc-2", "ds-1", "ah-1", "ghost"}).Draw(t, "dest"),
			Mode:           rapid.SampledFrom([]Mode{ModeGround, ModeAir}).Draw(t, "mode"),
			TransitMinutes: rapid.IntRange(1, 6).Draw(t, "transit"),
			Open:           rapid.Bool().Draw(t, "open"),
		}
	})
}

// TestDefaultOutboundLanePropIsTheBestCandidate: the chosen lane is an OPEN GROUND lane leaving
// the node, and no other such lane beats it on (destination rank, transit minutes, id); with no
// such lane nothing is chosen.
func TestDefaultOutboundLanePropIsTheBestCandidate(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		lanes := rapid.SliceOfN(propLaneGen(), 0, 8).Draw(t, "lanes")
		got, ok := DefaultOutboundLane("fc-1", lanes, propTypeOf)
		var best *LaneView
		for i := range lanes {
			l := lanes[i]
			if l.Origin == "fc-1" && l.Open && l.Mode == ModeGround && (best == nil || propBetter(l, *best)) {
				best = &l
			}
		}
		if (best != nil) != ok {
			t.Fatalf("chosen=%v, candidates exist=%v (%+v)", ok, best != nil, lanes)
		}
		if ok && (got.ID != best.ID || got.TransitMinutes != best.TransitMinutes || got.Destination != best.Destination) {
			t.Fatalf("chose %+v, best is %+v", got, *best)
		}
	})
}

// FuzzProfileValidate: Validate never panics on any profile text, and a profile it accepts has
// every clock parsing, every day a known weekday and a positive cap.
func FuzzProfileValidate(f *testing.F) {
	f.Add("America/Sao_Paulo", "monday", "06:00", "22:00", "2026-12-25", "18:00", 40, "HOUR", 10, 1)
	f.Add("", "x", "24:00", "", "2026-13-01", "7:5", -1, "WEEK", 0, 0)
	f.Fuzz(func(t *testing.T, tz, day, start, end, holiday, cutoff string, maxOrders int, unit string, capValue, revision int) {
		p := Profile{
			Revision: revision, Timezone: tz, Hours: map[string]Hours{day: {Start: start, End: end}}, Holidays: []string{holiday},
			Cutoffs: []Cutoff{{LocalTime: cutoff, Days: []string{day}, MaxOrders: maxOrders}}, Cap: ThroughputCap{Value: capValue, TimeUnit: unit},
		}
		if p.Validate() != nil {
			return
		}
		_, ok1 := ParseClock(start)
		_, ok2 := ParseClock(end)
		_, ok3 := ParseClock(cutoff)
		_, ok4 := ParseWeekday(day)
		if !ok1 || !ok2 || !ok3 || !ok4 || capValue < 1 || revision < 1 {
			t.Fatalf("Validate accepted %+v", p)
		}
		if _, err := time.Parse(time.DateOnly, holiday); err != nil {
			t.Fatalf("Validate accepted holiday %q", holiday)
		}
	})
}
