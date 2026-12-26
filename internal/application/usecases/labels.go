package usecases

import (
	"context"

	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// HandleLabelIssued applies LabelIssued (ADR 0002 A18) and keeps the package's
// delivery station when the label names one (ADR 0021).
func (s *Service) HandleLabelIssued(ctx context.Context, eventID string, in LabelIssuedInput) error {
	return s.consume(ctx, ConsumerShipping, eventID, func(ctx context.Context) ([]shared.Event, error) {
		vol, err := s.volumeRow(ctx, in.AssignmentID)
		if err != nil {
			return nil, err
		}
		added, err := vol.AddTracking(in.TrackingNumber)
		if err := s.saveIf(ctx, vol, added, err); err != nil {
			return nil, err
		}
		return nil, s.keepDestination(ctx, in.TrackingNumber, in.DestinationStationNodeID)
	})
}

// keepDestination stores a valid station. An absent one stores nothing; one
// that is not a node id is ignored, never a reason to lose the label (ADR 0021).
func (s *Service) keepDestination(ctx context.Context, trackingNumber, stationNodeID string) error {
	if stationNodeID == "" {
		return nil
	}
	if !shared.ValidID(stationNodeID) {
		s.Logger.WarnContext(ctx, "ignored a destinationStationNodeId that is not a valid node id",
			"trackingNumber", sanitizeLog(trackingNumber))
		return nil
	}
	return s.Destinations.Save(ctx, trackingNumber, stationNodeID)
}

// HandleLabelVoided applies LabelVoided: the tracking number leaves the
// projection and its delivery station is forgotten; the booking stays (ADR
// 0002 A18, ADR 0021).
func (s *Service) HandleLabelVoided(ctx context.Context, eventID string, in LabelVoidedInput) error {
	return s.consume(ctx, ConsumerShipping, eventID, func(ctx context.Context) ([]shared.Event, error) {
		if err := s.Destinations.Delete(ctx, in.TrackingNumber); err != nil {
			return nil, err
		}
		vol, err := s.Volumes.FindByTracking(ctx, in.TrackingNumber)
		if isNotFound(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return nil, s.saveIf(ctx, vol, vol.RemoveTracking(in.TrackingNumber), nil)
	})
}
