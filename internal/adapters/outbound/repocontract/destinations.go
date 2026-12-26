package repocontract

import (
	"context"
	"testing"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
)

var destinationCases = []named{
	{"a saved station is read back, replaced and a miss is ErrNotFound", destinationRoundTrip},
	{"Delete forgets one package and a miss is not an error", destinationDelete},
	{"a write rolls back with its unit of work", destinationRollback},
}

func destinationRoundTrip(t *testing.T, f Fixture) {
	ctx := context.Background()
	_, err := f.Destinations.Get(ctx, "TN-1")
	wantErr(t, err, ports.ErrNotFound)
	noErr(t, f.Destinations.Save(ctx, "TN-1", "ds-1"))
	noErr(t, f.Destinations.Save(ctx, "TN-1", "ds-2"))
	got, err := f.Destinations.Get(ctx, "TN-1")
	noErr(t, err)
	if got != "ds-2" {
		t.Fatalf("station = %q, want ds-2", got)
	}
}

func destinationDelete(t *testing.T, f Fixture) {
	ctx := context.Background()
	noErr(t, f.Destinations.Save(ctx, "TN-1", "ds-1"))
	noErr(t, f.Destinations.Save(ctx, "TN-2", "ds-2"))
	noErr(t, f.Destinations.Delete(ctx, "TN-1"))
	noErr(t, f.Destinations.Delete(ctx, "TN-1"))
	_, err := f.Destinations.Get(ctx, "TN-1")
	wantErr(t, err, ports.ErrNotFound)
	got, err := f.Destinations.Get(ctx, "TN-2")
	noErr(t, err)
	if got != "ds-2" {
		t.Fatalf("station of the other package = %q", got)
	}
}

func destinationRollback(t *testing.T, f Fixture) {
	ctx := context.Background()
	err := f.UoW.Do(ctx, func(ctx context.Context) error {
		noErr(t, f.Destinations.Save(ctx, "TN-1", "ds-1"))
		return errBoom
	})
	wantErr(t, err, errBoom)
	_, err = f.Destinations.Get(ctx, "TN-1")
	wantErr(t, err, ports.ErrNotFound)
}
