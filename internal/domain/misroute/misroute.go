// Package misroute is the record of a refused scan (ADR 0021): a package was
// scanned towards a delivery station other than its own. It holds the two
// misroute rules and the Misroute record, which is written once and never
// changed. A package of unknown destination is never misrouted.
package misroute

import (
	"errors"
	"fmt"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/container"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/load"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// ErrPackageMisrouted: the scan would send the package the wrong way (409).
var ErrPackageMisrouted = errors.New("package misrouted")

// ID identifies a misroute (misrouteId).
type ID string

// Scan is one scan to be checked: into a container (ContainerID set) or
// directly onto a load (LoadID set). An empty StationNodeID is an unknown
// destination; an empty PlannedDepartureID means the sort plan names none.
type Scan struct {
	TrackingNumber string
	// NodeID is the sort node the package was scanned at.
	NodeID string
	// StationNodeID is the delivery station of the package.
	StationNodeID string

	ContainerID            container.ID
	ContainerStationNodeID string

	LoadID      load.ID
	DepartureID departure.ID
	// DepartureDestinationNodeID is where the trip of the load ends.
	DepartureDestinationNodeID string
	// PlannedDepartureID is the departure the sort plan of the node, on the
	// departure's local date, names for the package's station.
	PlannedDepartureID departure.ID
}

// RefusalError is the error of a misrouted scan; it matches ErrPackageMisrouted and
// carries the facts to record.
type RefusalError struct {
	Scan   Scan
	reason string
}

// Error names the package and where it belongs.
func (r *RefusalError) Error() string {
	return fmt.Sprintf("%s: %s is for station %s, %s", ErrPackageMisrouted, r.Scan.TrackingNumber, r.Scan.StationNodeID, r.reason)
}

// Unwrap makes a RefusalError match ErrPackageMisrouted.
func (r *RefusalError) Unwrap() error { return ErrPackageMisrouted }

// CheckContainer refuses a scan into a container of another station.
func (s Scan) CheckContainer() error {
	if s.StationNodeID == "" || s.StationNodeID == s.ContainerStationNodeID {
		return nil
	}
	return &RefusalError{Scan: s, reason: fmt.Sprintf("container %s is for station %s", s.ContainerID, s.ContainerStationNodeID)}
}

// CheckLoad refuses a scan onto a load when the sort plan sends the package's
// station to another departure and the load does not end at that station.
func (s Scan) CheckLoad() error {
	if s.StationNodeID == "" || s.PlannedDepartureID == "" {
		return nil
	}
	if s.PlannedDepartureID == s.DepartureID || s.StationNodeID == s.DepartureDestinationNodeID {
		return nil
	}
	return &RefusalError{Scan: s, reason: fmt.Sprintf("the sort plan sends it to departure %s, not %s", s.PlannedDepartureID, s.DepartureID)}
}

// Misroute is one recorded refusal.
type Misroute struct {
	ID         ID
	Scan       Scan
	DetectedAt time.Time
}

// Record makes the Misroute of a refused scan and raises PackageMisrouted.
func Record(id ID, s Scan, now time.Time) (Misroute, []shared.Event) {
	at := now.UTC()
	return Misroute{ID: id, Scan: s, DetectedAt: at},
		[]shared.Event{PackageMisrouted{Header: shared.Header{Version: 1, At: at}, MisrouteID: id, Scan: s}}
}
