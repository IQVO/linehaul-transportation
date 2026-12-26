// Package container is the Container aggregate (ADR 0021): a bag, cage or
// pallet of packages that share one destination delivery station, built at a
// sortation center.
//
// States: OPEN, CLOSED; transition OPEN -> CLOSED (CloseContainer). AddPackage
// adds a tracking number while OPEN. Invariants: a package is in at most one
// OPEN or CLOSED container (ErrPackageAlreadyContained, decided with the answer
// of the repository) and is not put into a container while it is on an active
// load (load.ErrPackageAlreadyLoaded); an empty container is not closed
// (ErrContainerEmpty); opening needs a sort plan entry for the station
// (ErrNoSortPlanEntry).
package container

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/load"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

var (
	// ErrNoSortPlanEntry: today's sort plan of the node has no entry for the station (409).
	ErrNoSortPlanEntry = errors.New("no sort plan entry for the station")
	// ErrPackageAlreadyContained: a package is in at most one OPEN or CLOSED container (409).
	ErrPackageAlreadyContained = errors.New("package already contained")
	// ErrContainerEmpty: a container without packages is not closed (409).
	ErrContainerEmpty = errors.New("container is empty")
)

// ID identifies a container (containerId).
type ID string

// Kind is the physical kind of a container.
type Kind string

// The three container kinds.
const (
	KindBag    Kind = "BAG"
	KindCage   Kind = "CAGE"
	KindPallet Kind = "PALLET"
)

// Valid reports whether k is one of the three kinds.
func (k Kind) Valid() bool { return k == KindBag || k == KindCage || k == KindPallet }

// State is the lifecycle state of a container.
type State string

// The container states.
const (
	StateOpen   State = "OPEN"
	StateClosed State = "CLOSED"
)

// Container is the aggregate root.
type Container struct {
	id       ID
	nodeID   string
	kind     Kind
	station  string
	packages []string
	state    State
	closedAt time.Time
	version  int64
}

// Snapshot is the persisted form of a container. Restore validates it.
type Snapshot struct {
	ID              ID
	NodeID          string
	Kind            Kind
	StationNodeID   string
	TrackingNumbers []string
	State           State
	ClosedAt        time.Time
	Version         int64
}

// Open creates an empty OPEN container at a node for one delivery station.
func Open(id ID, nodeID string, kind Kind, stationNodeID string) (*Container, error) {
	if err := validateRefs(id, nodeID, kind, stationNodeID); err != nil {
		return nil, err
	}
	return &Container{id: id, nodeID: nodeID, kind: kind, station: stationNodeID, packages: []string{}, state: StateOpen, version: 1}, nil
}

func validateRefs(id ID, nodeID string, kind Kind, stationNodeID string) error {
	for _, f := range []struct{ name, v string }{{"containerId", string(id)}, {"nodeId", nodeID}, {"destinationStationNodeId", stationNodeID}} {
		if !shared.ValidID(f.v) {
			return shared.Invalid("%s %q is not a valid id", f.name, f.v)
		}
	}
	if !kind.Valid() {
		return shared.Invalid("kind %q must be BAG, CAGE or PALLET", kind)
	}
	return nil
}

// AddPackage adds a tracking number to an OPEN container. A tracking number
// already in this container changes nothing and reports added=false.
// otherContained and onLoad are the repositories' answers to "is it in another
// OPEN or CLOSED container" and "is it on an OPEN or CLOSED load".
func (c *Container) AddPackage(tracking string, otherContained, onLoad bool) (added bool, err error) {
	if !shared.ValidTextN(tracking, load.MaxTrackingNumber) {
		return false, shared.Invalid("trackingNumber must be 1 to %d characters, trimmed, without control characters", load.MaxTrackingNumber)
	}
	if c.state != StateOpen {
		return false, c.illegal("AddPackage")
	}
	if slices.Contains(c.packages, tracking) {
		return false, nil
	}
	if otherContained {
		return false, fmt.Errorf("%w: %s", ErrPackageAlreadyContained, tracking)
	}
	if onLoad {
		return false, fmt.Errorf("%w: %s", load.ErrPackageAlreadyLoaded, tracking)
	}
	c.packages = append(c.packages, tracking)
	c.version++
	return true, nil
}

// Close moves OPEN to CLOSED (CloseContainer) and raises ContainerClosed with
// the manifest.
func (c *Container) Close(now time.Time) ([]shared.Event, error) {
	if c.state != StateOpen {
		return nil, c.illegal("CloseContainer")
	}
	if len(c.packages) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrContainerEmpty, c.id)
	}
	c.state = StateClosed
	c.closedAt = now.UTC()
	c.version++
	return []shared.Event{ContainerClosed{
		Header: shared.Header{Version: c.version, At: c.closedAt}, ContainerID: c.id, NodeID: c.nodeID, Kind: c.kind,
		StationNodeID: c.station, TrackingNumbers: slices.Clone(c.packages), ClosedAt: c.closedAt,
	}}, nil
}

func (c *Container) illegal(command string) error {
	return fmt.Errorf("%w: %s on container %s in state %s", shared.ErrIllegalTransition, command, c.id, c.state)
}

// ID returns the containerId.
func (c *Container) ID() ID { return c.id }

// State returns the lifecycle state.
func (c *Container) State() State { return c.state }

// Version returns the optimistic-lock version.
func (c *Container) Version() int64 { return c.version }

// Snapshot returns the persisted form.
func (c *Container) Snapshot() Snapshot {
	return Snapshot{
		ID: c.id, NodeID: c.nodeID, Kind: c.kind, StationNodeID: c.station,
		TrackingNumbers: slices.Clone(c.packages), State: c.state, ClosedAt: c.closedAt, Version: c.version,
	}
}

// Restore rebuilds a container from its persisted form and validates it.
func Restore(s Snapshot) (*Container, error) {
	if err := validateRefs(s.ID, s.NodeID, s.Kind, s.StationNodeID); err != nil {
		return nil, shared.Corrupt("container %s: %v", s.ID, err)
	}
	if err := validateState(s); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, p := range s.TrackingNumbers {
		if !shared.ValidTextN(p, load.MaxTrackingNumber) || seen[p] {
			return nil, shared.Corrupt("container %s: tracking number %q is invalid or repeated", s.ID, p)
		}
		seen[p] = true
	}
	return &Container{
		id: s.ID, nodeID: s.NodeID, kind: s.Kind, station: s.StationNodeID,
		packages: append([]string{}, s.TrackingNumbers...), state: s.State, closedAt: shared.UTC(s.ClosedAt), version: s.Version,
	}, nil
}

func validateState(s Snapshot) error {
	if s.State != StateOpen && s.State != StateClosed {
		return shared.Corrupt("container %s: state %q", s.ID, s.State)
	}
	closed := s.State == StateClosed
	if closed == s.ClosedAt.IsZero() || (closed && len(s.TrackingNumbers) == 0) {
		return shared.Corrupt("container %s: closedAt or manifest does not match state %s", s.ID, s.State)
	}
	if s.Version < 1 {
		return shared.Corrupt("container %s: version %d", s.ID, s.Version)
	}
	return nil
}
