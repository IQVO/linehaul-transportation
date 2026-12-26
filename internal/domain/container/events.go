package container

import (
	"time"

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

var _ shared.Event = ContainerClosed{}
