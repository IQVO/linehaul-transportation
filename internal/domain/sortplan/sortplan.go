// Package sortplan is the SortPlan aggregate (ADR 0021): for one sort node and
// one local date it maps each delivery station to one departure and a sort
// position. It is published and replaced whole.
//
// Invariants: a station appears once in a plan; the node is a sortation center
// (ErrNotSortationCenter); every departure of the plan leaves that node
// (ErrDepartureNotAtNode), is SCHEDULED (departure.ErrDepartureClosed), is
// LINEHAUL or AIR and departs on the plan's date in the node's time zone.
package sortplan

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

var (
	// ErrNotSortationCenter: sort plans exist only for sortation centers (422).
	ErrNotSortationCenter = errors.New("node is not a sortation center")
	// ErrDepartureNotAtNode: a departure of a plan leaves the plan's node (422).
	ErrDepartureNotAtNode = errors.New("departure is not at the node")
)

const (
	// MaxEntries is the most stations one plan holds.
	MaxEntries = 500
	// MaxSortPosition is the longest accepted sort position.
	MaxSortPosition = 32
)

// Entry sends the packages of one delivery station to a departure.
type Entry struct {
	StationNodeID string
	DepartureID   departure.ID
	SortPosition  string
}

// Plan is the aggregate root, identified by node and date. Its version is the
// revision of the plan.
type Plan struct {
	nodeID   string
	date     string
	entries  []Entry
	revision int64
}

// Snapshot is the persisted form of a plan. Restore validates it.
type Snapshot struct {
	NodeID   string
	Date     string
	Entries  []Entry
	Revision int64
}

// ValidateKey checks the identity of a plan: a node id and a YYYY-MM-DD date.
func ValidateKey(nodeID, date string) error {
	if !shared.ValidID(nodeID) {
		return shared.Invalid("nodeId %q is not a valid id", nodeID)
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return shared.Invalid("date %q is not a YYYY-MM-DD date", date)
	}
	return nil
}

// ValidateEntries checks what a plan's entries must satisfy on their own.
func ValidateEntries(entries []Entry) error {
	if len(entries) > MaxEntries {
		return shared.Invalid("a sort plan holds at most %d entries", MaxEntries)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if !shared.ValidID(e.StationNodeID) {
			return shared.Invalid("destinationStationNodeId %q is not a valid id", e.StationNodeID)
		}
		if !shared.ValidID(string(e.DepartureID)) {
			return shared.Invalid("departureId %q is not a valid id", e.DepartureID)
		}
		if !shared.ValidTextN(e.SortPosition, MaxSortPosition) {
			return shared.Invalid("sortPosition must be 1 to %d characters, trimmed, without control characters", MaxSortPosition)
		}
		if seen[e.StationNodeID] {
			return shared.Invalid("station %s appears more than once", e.StationNodeID)
		}
		seen[e.StationNodeID] = true
	}
	return nil
}

// CheckNode refuses a node that is not a sortation center.
func CheckNode(n network.NodeView) error {
	if n.Type != network.SortationCenter {
		return fmt.Errorf("%w: %s", ErrNotSortationCenter, n.ID)
	}
	return nil
}

// CheckDeparture refuses a departure that a plan of node on date may not use.
func CheckDeparture(node network.NodeView, date string, d *departure.Departure) error {
	s := d.Snapshot()
	if s.OriginNodeID != node.ID {
		return fmt.Errorf("%w: departure %s leaves %s, not %s", ErrDepartureNotAtNode, s.ID, s.OriginNodeID, node.ID)
	}
	if s.State != departure.StateScheduled {
		return fmt.Errorf("%w: departure %s is %s", departure.ErrDepartureClosed, s.ID, s.State)
	}
	if s.Kind != departure.KindLinehaul && s.Kind != departure.KindAir {
		return shared.Invalid("departure %s is %s, a sort plan uses LINEHAUL or AIR departures", s.ID, s.Kind)
	}
	loc, err := time.LoadLocation(node.Timezone)
	if err != nil || node.Timezone == "" {
		return shared.Invalid("node %s has no usable time zone", node.ID)
	}
	if local := s.DepartsAt.In(loc).Format(time.DateOnly); local != date {
		return shared.Invalid("departure %s departs on %s at the node, not on %s", s.ID, local, date)
	}
	return nil
}

// Publish creates revision 1 of the plan of a node and date.
func Publish(nodeID, date string, entries []Entry, now time.Time) (*Plan, []shared.Event, error) {
	if err := ValidateKey(nodeID, date); err != nil {
		return nil, nil, err
	}
	if err := ValidateEntries(entries); err != nil {
		return nil, nil, err
	}
	p := &Plan{nodeID: nodeID, date: date, entries: slices.Clone(entries), revision: 1}
	return p, p.published(now), nil
}

// Replace swaps every entry of the plan and bumps the revision. The same
// entries in the same order change nothing and raise nothing.
func (p *Plan) Replace(entries []Entry, now time.Time) ([]shared.Event, error) {
	if err := ValidateEntries(entries); err != nil {
		return nil, err
	}
	if slices.Equal(p.entries, entries) {
		return nil, nil
	}
	p.entries = slices.Clone(entries)
	p.revision++
	return p.published(now), nil
}

func (p *Plan) published(now time.Time) []shared.Event {
	return []shared.Event{SortPlanPublished{
		Header: shared.Header{Version: p.revision, At: now.UTC()},
		NodeID: p.nodeID, Date: p.date, Entries: slices.Clone(p.entries),
	}}
}

// EntryFor returns the entry of a delivery station, if the plan has one.
func (p *Plan) EntryFor(stationNodeID string) (Entry, bool) {
	for _, e := range p.entries {
		if e.StationNodeID == stationNodeID {
			return e, true
		}
	}
	return Entry{}, false
}

// Version returns the revision, the optimistic-lock version of the plan.
func (p *Plan) Version() int64 { return p.revision }

// Snapshot returns the persisted form.
func (p *Plan) Snapshot() Snapshot {
	return Snapshot{NodeID: p.nodeID, Date: p.date, Entries: slices.Clone(p.entries), Revision: p.revision}
}

// Restore rebuilds a plan from its persisted form and validates it.
func Restore(s Snapshot) (*Plan, error) {
	if err := ValidateKey(s.NodeID, s.Date); err != nil {
		return nil, shared.Corrupt("sort plan: %v", err)
	}
	if err := ValidateEntries(s.Entries); err != nil {
		return nil, shared.Corrupt("sort plan %s %s: %v", s.NodeID, s.Date, err)
	}
	if s.Revision < 1 {
		return nil, shared.Corrupt("sort plan %s %s: revision %d", s.NodeID, s.Date, s.Revision)
	}
	return &Plan{nodeID: s.NodeID, date: s.Date, entries: slices.Clone(s.Entries), revision: s.Revision}, nil
}
