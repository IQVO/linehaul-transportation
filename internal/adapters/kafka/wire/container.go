package wire

import (
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/container"
)

type containerClosed struct {
	ContainerID              string    `json:"containerId"`
	NodeID                   string    `json:"nodeId"`
	Kind                     string    `json:"kind"`
	DestinationStationNodeID string    `json:"destinationStationNodeId"`
	TrackingNumbers          []string  `json:"trackingNumbers"`
	ClosedAt                 time.Time `json:"closedAt"`
}

func containerClosedData(e container.ContainerClosed) containerClosed {
	return containerClosed{string(e.ContainerID), e.NodeID, string(e.Kind), e.StationNodeID, strs(e.TrackingNumbers), utc(e.ClosedAt)}
}
