package views

// SortPlan is the REST view of a sort plan; the entries are always present.
type SortPlan struct {
	NodeID   string          `json:"nodeId"`
	Date     string          `json:"date"`
	Revision int64           `json:"revision"`
	Entries  []SortPlanEntry `json:"entries"`
}

// SortPlanEntry is one station of a plan. DepartureState is the current state
// of the departure: anything but SCHEDULED means the plan must be republished.
type SortPlanEntry struct {
	DestinationStationNodeID string `json:"destinationStationNodeId"`
	DepartureID              string `json:"departureId"`
	SortPosition             string `json:"sortPosition"`
	DepartureState           string `json:"departureState"`
}
