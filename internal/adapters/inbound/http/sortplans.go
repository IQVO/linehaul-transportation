package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

type sortPlanEntryBody struct {
	DestinationStationNodeID string `json:"destinationStationNodeId"`
	DepartureID              string `json:"departureId"`
	SortPosition             string `json:"sortPosition"`
}

type sortPlanBody struct {
	Entries []sortPlanEntryBody `json:"entries"`
}

// handlePublishSortPlan: 201 for a new plan, 200 when it was replaced (or
// already held these entries).
func (s *Server) handlePublishSortPlan(w http.ResponseWriter, r *http.Request) {
	var b sortPlanBody
	if err := decodeBody(r, &b); err != nil {
		writeError(w, r, err)
		return
	}
	cmd := usecases.PublishSortPlanCommand{NodeID: chi.URLParam(r, "nodeId"), Date: chi.URLParam(r, "date")}
	if b.Entries != nil {
		cmd.Entries = make([]sortplan.Entry, len(b.Entries))
	}
	for i, e := range b.Entries {
		cmd.Entries[i] = sortplan.Entry{StationNodeID: e.DestinationStationNodeID, DepartureID: departure.ID(e.DepartureID), SortPosition: e.SortPosition}
	}
	v, created, err := s.Service.PublishSortPlan(r.Context(), cmd)
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	respond(w, r, status, v, err)
}

func (s *Server) handleGetSortPlan(w http.ResponseWriter, r *http.Request) {
	v, err := s.Service.GetSortPlan(r.Context(), chi.URLParam(r, "nodeId"), chi.URLParam(r, "date"))
	respond(w, r, http.StatusOK, v, err)
}
