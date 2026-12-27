package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
)

type openContainerBody struct {
	NodeID                   string `json:"nodeId"`
	Kind                     string `json:"kind"`
	DestinationStationNodeID string `json:"destinationStationNodeId"`
}

func (s *Server) handleOpenContainer(w http.ResponseWriter, r *http.Request) {
	var b openContainerBody
	if err := decodeBody(r, &b); err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.OpenContainer(r.Context(), usecases.OpenContainerCommand(b))
	respond(w, r, http.StatusCreated, v, err)
}

func (s *Server) handleGetContainer(w http.ResponseWriter, r *http.Request) {
	v, err := s.Service.GetContainer(r.Context(), chi.URLParam(r, "containerId"))
	respond(w, r, http.StatusOK, v, err)
}

func (s *Server) handleAddPackageToContainer(w http.ResponseWriter, r *http.Request) {
	var b addPackageBody
	if err := decodeBody(r, &b); err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.AddPackageToContainer(r.Context(), chi.URLParam(r, "containerId"), b.TrackingNumber)
	respond(w, r, http.StatusOK, v, err)
}

func (s *Server) handleCloseContainer(w http.ResponseWriter, r *http.Request) {
	v, err := s.Service.CloseContainer(r.Context(), chi.URLParam(r, "containerId"))
	respond(w, r, http.StatusOK, v, err)
}

type loadContainerBody struct {
	ContainerID string `json:"containerId"`
}

func (s *Server) handleLoadContainer(w http.ResponseWriter, r *http.Request) {
	var b loadContainerBody
	if err := decodeBody(r, &b); err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.LoadContainer(r.Context(), chi.URLParam(r, "loadId"), b.ContainerID)
	respond(w, r, http.StatusOK, v, err)
}
