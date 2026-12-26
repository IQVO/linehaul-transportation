package kafka

import (
	"context"
	"errors"
	"testing"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
)

func TestShippingHandlers_KeepTheDeliveryStationUntilTheLabelIsVoided(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.mustSend("ship", TypeLabelIssued, "s1", map[string]any{"assignmentId": "as-1", "trackingNumber": "TRK1", "destinationStationNodeId": "ds-1"})
	r.mustSend("ship", TypeLabelIssued, "s2", map[string]any{"assignmentId": "as-1", "trackingNumber": "TRK2"})
	if got, err := r.store.Destinations().Get(ctx, "TRK1"); err != nil || got != "ds-1" {
		t.Fatalf("station of TRK1 = %q, %v", got, err)
	}
	if _, err := r.store.Destinations().Get(ctx, "TRK2"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("a payload without a station must store none, got err %v", err)
	}
	r.mustSend("ship", TypeLabelVoided, "s3", map[string]any{"trackingNumber": "TRK1"})
	if _, err := r.store.Destinations().Get(ctx, "TRK1"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("station survived LabelVoided: %v", err)
	}
}
