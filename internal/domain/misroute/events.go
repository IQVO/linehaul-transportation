package misroute

import "github.com/claudioed/linehaul-transportation/internal/domain/shared"

// PackageMisrouted is raised by Record. The time of the event is when the scan
// was refused.
type PackageMisrouted struct {
	shared.Header
	MisrouteID ID
	Scan       Scan
}

// EventName returns "PackageMisrouted".
func (PackageMisrouted) EventName() string { return "PackageMisrouted" }

// Entity returns "misroute".
func (PackageMisrouted) Entity() string { return "misroute" }

// SubjectID returns the misrouteId.
func (e PackageMisrouted) SubjectID() string { return string(e.MisrouteID) }

var _ shared.Event = PackageMisrouted{}
