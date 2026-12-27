package container

import (
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/load"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// ContainerClosed is raised by Close; it carries the manifest.
type ContainerClosed struct {
	shared.Header
	ContainerID     ID
	NodeID          string
	Kind            Kind
	StationNodeID   string
	TrackingNumbers []string
	ClosedAt        time.Time
}

// EventName returns "ContainerClosed".
func (ContainerClosed) EventName() string { return "ContainerClosed" }

// Entity returns "container".
func (ContainerClosed) Entity() string { return "container" }

// SubjectID returns the containerId.
func (e ContainerClosed) SubjectID() string { return string(e.ContainerID) }

// ContainerLoaded is raised by MarkLoaded (analytics only).
type ContainerLoaded struct {
	shared.Header
	ContainerID   ID
	LoadID        load.ID
	DepartureID   departure.ID
	NodeID        string
	StationNodeID string
	PackageCount  int
	LoadedAt      time.Time
}

// EventName returns "ContainerLoaded".
func (ContainerLoaded) EventName() string { return "ContainerLoaded" }

// Entity returns "container".
func (ContainerLoaded) Entity() string { return "container" }

// SubjectID returns the containerId.
func (e ContainerLoaded) SubjectID() string { return string(e.ContainerID) }

var (
	_ shared.Event = ContainerClosed{}
	_ shared.Event = ContainerLoaded{}
)
