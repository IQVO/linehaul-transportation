package usecases_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/application/repository"
	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
)

// HorizonRoll's sweep of CLOSED lanes (ADR 0018): at most 100 lanes that
// still have SCHEDULED departures ahead per roll, a version conflict with
// another replica retried once.

func TestHorizonRollSweepsAtMostOneHundredClosedLanesPerRoll(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 101; i++ {
		lane := fmt.Sprintf("lane-%03d", i)
		e.lane(lane, "n-fc", "n-sc", network.ModeGround, false)
		e.departureOnLane("dep-"+lane, lane, departure.KindLinehaul, time.Hour, 5)
	}
	e.generate()
	if got := len(e.listAll(repository.DepartureFilter{State: departure.StateScheduled})); got != 1 {
		t.Fatalf("after one roll %d departures of closed lanes are left, want the 1 past the bound of 100 lanes", got)
	}
	e.generate()
	if got := len(e.listAll(repository.DepartureFilter{State: departure.StateScheduled})); got != 0 {
		t.Fatalf("after two rolls %d are left", got)
	}
}

// conflictOnce answers the first Save of a departure with ErrConcurrentUpdate,
// as when another replica's roll cancelled it first.
type conflictOnce struct {
	ports.DepartureRepository
	armed bool
}

func (c *conflictOnce) Save(ctx context.Context, d *departure.Departure) error {
	if c.armed {
		c.armed = false
		return ports.ErrConcurrentUpdate
	}
	return c.DepartureRepository.Save(ctx, d)
}

func TestHorizonRollRetriesAClosedLaneOnceOnAVersionConflict(t *testing.T) {
	conflict := &conflictOnce{}
	e := newEnv(t, func(d *usecases.Deps) { conflict.DepartureRepository = d.Departures; d.Departures = conflict })
	e.lane("lane-1", "n-fc", "n-sc", network.ModeGround, false)
	e.departureOnLane("dep-1", "lane-1", departure.KindLinehaul, time.Hour, 5)
	conflict.armed = true
	if rep := e.generate(); rep.Failed != 0 {
		t.Fatalf("report = %+v, want a conflict retried, not failed", rep)
	}
	if got := e.departure("dep-1").State(); got != departure.StateCancelled {
		t.Fatalf("dep-1 is %s after the retried conflict", got)
	}
}
