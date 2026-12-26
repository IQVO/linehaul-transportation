package wire

import "github.com/claudioed/linehaul-transportation/internal/domain/sortplan"

type sortPlanPublished struct {
	NodeID   string          `json:"nodeId"`
	Date     string          `json:"date"`
	Revision int64           `json:"revision"`
	Entries  []sortPlanEntry `json:"entries"`
}

type sortPlanEntry struct {
	DestinationStationNodeID string `json:"destinationStationNodeId"`
	DepartureID              string `json:"departureId"`
	SortPosition             string `json:"sortPosition"`
}

func sortPlanData(e sortplan.SortPlanPublished) sortPlanPublished {
	out := sortPlanPublished{NodeID: e.NodeID, Date: e.Date, Revision: e.Version, Entries: make([]sortPlanEntry, 0, len(e.Entries))}
	for _, x := range e.Entries {
		out.Entries = append(out.Entries, sortPlanEntry{x.StationNodeID, string(x.DepartureID), x.SortPosition})
	}
	return out
}
