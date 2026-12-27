package views

import (
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/container"
)

// Container is the REST view of a container; the manifest is always present.
type Container struct {
	ContainerID              string     `json:"containerId"`
	NodeID                   string     `json:"nodeId"`
	Kind                     string     `json:"kind"`
	DestinationStationNodeID string     `json:"destinationStationNodeId"`
	PackageCount             int        `json:"packageCount"`
	TrackingNumbers          []string   `json:"trackingNumbers"`
	State                    string     `json:"state"`
	ClosedAt                 *time.Time `json:"closedAt,omitempty"`
}

// FromContainer builds the view of a container.
func FromContainer(c *container.Container) Container {
	s := c.Snapshot()
	out := Container{
		ContainerID: string(s.ID), NodeID: s.NodeID, Kind: string(s.Kind), DestinationStationNodeID: s.StationNodeID,
		PackageCount: len(s.TrackingNumbers), TrackingNumbers: append([]string{}, s.TrackingNumbers...), State: string(s.State),
	}
	if !s.ClosedAt.IsZero() {
		out.ClosedAt = &s.ClosedAt
	}
	return out
}
