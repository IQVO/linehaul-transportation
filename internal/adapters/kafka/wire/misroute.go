package wire

import (
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/misroute"
)

// packageMisrouted carries containerId and containerStationNodeId for a scan
// into a container, loadId, departureId and plannedDepartureId for a scan onto
// a load.
type packageMisrouted struct {
	MisrouteID               string    `json:"misrouteId"`
	TrackingNumber           string    `json:"trackingNumber"`
	NodeID                   string    `json:"nodeId"`
	DestinationStationNodeID string    `json:"destinationStationNodeId"`
	ContainerID              string    `json:"containerId,omitempty"`
	ContainerStationNodeID   string    `json:"containerStationNodeId,omitempty"`
	LoadID                   string    `json:"loadId,omitempty"`
	DepartureID              string    `json:"departureId,omitempty"`
	PlannedDepartureID       string    `json:"plannedDepartureId,omitempty"`
	DetectedAt               time.Time `json:"detectedAt"`
}

func misroutedData(e misroute.PackageMisrouted) packageMisrouted {
	s := e.Scan
	return packageMisrouted{
		MisrouteID: string(e.MisrouteID), TrackingNumber: s.TrackingNumber, NodeID: s.NodeID, DestinationStationNodeID: s.StationNodeID,
		ContainerID: string(s.ContainerID), ContainerStationNodeID: s.ContainerStationNodeID,
		LoadID: string(s.LoadID), DepartureID: string(s.DepartureID), PlannedDepartureID: string(s.PlannedDepartureID),
		DetectedAt: utc(e.OccurredAt()),
	}
}
