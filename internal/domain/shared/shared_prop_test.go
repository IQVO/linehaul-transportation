package shared

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// TestUTCProp: UTC keeps the zero time zero and otherwise keeps the instant, moves it to UTC and is
// idempotent, whatever the zone of the input.
func TestUTCProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		if rapid.IntRange(0, 4).Draw(t, "zero") == 0 {
			if got := UTC(time.Time{}); !got.IsZero() || got != (time.Time{}) {
				t.Fatalf("UTC(zero) = %v", got)
			}
			return
		}
		at := time.Unix(rapid.Int64Range(-1<<34, 1<<34).Draw(t, "sec"), rapid.Int64Range(0, 999_999_999).Draw(t, "nsec"))
		at = at.In(time.FixedZone("z", rapid.IntRange(-14, 14).Draw(t, "offsetH")*3600))
		got := UTC(at)
		if !got.Equal(at) || got.Location() != time.UTC || UTC(got) != got {
			t.Fatalf("UTC(%v) = %v", at, got)
		}
	})
}

var propHexID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// TestDeterministicIDProp: the id is the prefix plus 32 lowercase hex characters, the same parts
// always give the same id, and two different lists of parts without the "|" separator never give
// the same id (a collision of 128 bits of SHA-256 is not expected).
func TestDeterministicIDProp(t *testing.T) {
	part := rapid.StringMatching(`[a-zA-Z0-9:-]{0,6}`)
	rapid.Check(t, func(t *rapid.T) {
		a := rapid.SliceOfN(part, 0, 4).Draw(t, "a")
		b := rapid.SliceOfN(part, 0, 4).Draw(t, "b")
		ida, idb := DeterministicID("dep-", a...), DeterministicID("dep-", b...)
		if !strings.HasPrefix(ida, "dep-") || !propHexID.MatchString(strings.TrimPrefix(ida, "dep-")) || !ValidID(ida) {
			t.Fatalf("id %q is not dep- plus 32 hex characters", ida)
		}
		if DeterministicID("dep-", slices.Clone(a)...) != ida {
			t.Fatalf("the same parts %q gave two ids", a)
		}
		same := strings.Join(a, "|") == strings.Join(b, "|")
		if (ida == idb) != same {
			t.Fatalf("parts %q and %q: ids %q %q", a, b, ida, idb)
		}
	})
}
