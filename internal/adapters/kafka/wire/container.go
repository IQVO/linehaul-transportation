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

type containerLoaded struct {
	ContainerID              string    `json:"containerId"`
	LoadID                   string    `json:"loadId"`
	DepartureID              string    `json:"departureId"`
	NodeID                   string    `json:"nodeId"`
	DestinationStationNodeID string    `json:"destinationStationNodeId"`
	PackageCount             int       `json:"packageCount"`
	LoadedAt                 time.Time `json:"loadedAt"`
}

func containerLoadedData(e container.ContainerLoaded) containerLoaded {
	return containerLoaded{string(e.ContainerID), string(e.LoadID), string(e.DepartureID), e.NodeID, e.StationNodeID, e.PackageCount, utc(e.LoadedAt)}
}
