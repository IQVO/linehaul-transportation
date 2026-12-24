package shared

import (
	"regexp"
	"strings"
	"testing"
)

var propIDForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)

// FuzzValidID: ValidID accepts exactly 1 to 64 characters of A-Z a-z 0-9 . _ : - starting with a
// letter or digit (checked against a regular expression), and never panics on arbitrary bytes.
func FuzzValidID(f *testing.F) {
	for _, s := range []string{"dep-1", "a", "", "-a", "a b", "é", strings.Repeat("a", 64), strings.Repeat("a", 65), "a\x00", "a\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := ValidID(s), propIDForm.MatchString(s); got != want {
			t.Fatalf("ValidID(%q) = %v, the documented form says %v", s, got, want)
		}
	})
}

// FuzzValidText: an accepted text is non-empty, trimmed, within the limit, and free of control
// characters; ValidText and ValidTextN(MaxText) agree. It never panics on arbitrary bytes.
func FuzzValidText(f *testing.F) {
	for _, s := range []string{"planner", "", " x", "x ", "a\tb", "a\x7f", "é", strings.Repeat("é", 201), "\u00a0x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		ok := ValidText(s)
		if ok != ValidTextN(s, MaxText) {
			t.Fatalf("ValidText and ValidTextN disagree on %q", s)
		}
		if !ok {
			return
		}
		if s == "" || strings.TrimSpace(s) != s || len([]rune(s)) > MaxText {
			t.Fatalf("ValidText accepted %q", s)
		}
		for _, r := range s {
			if r < 0x20 || r == 0x7f {
				t.Fatalf("ValidText accepted the control character %U in %q", r, s)
			}
		}
	})
}
