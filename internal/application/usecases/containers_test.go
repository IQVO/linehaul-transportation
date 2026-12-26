package usecases_test

import (
	"errors"
	"testing"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
	"github.com/claudioed/linehaul-transportation/internal/application/views"
	"github.com/claudioed/linehaul-transportation/internal/domain/container"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

// containerWorld is sortWorld with today's plan of n-sc serving n-ds.
func containerWorld(e *env) {
	sortWorld(e)
	e.must(publishPlan(e, "dep-1"))
}

func openCage(e *env) (views.Container, error) {
	return e.svc.OpenContainer(e.ctx, usecases.OpenContainerCommand{NodeID: "n-sc", Kind: "CAGE", DestinationStationNodeID: "n-ds"})
}

func cageOpened(e *env) {
	containerWorld(e)
	_, err := openCage(e)
	e.must(err)
}

func cageFilled(e *env) {
	cageOpened(e)
	_, err := e.svc.AddPackageToContainer(e.ctx, "container-1", "TN1")
	e.must(err)
}

func TestOpenContainerRefusals(t *testing.T) {
	cmd := func(node, kind, station string) usecases.OpenContainerCommand {
		return usecases.OpenContainerCommand{NodeID: node, Kind: kind, DestinationStationNodeID: station}
	}
	for name, tc := range map[string]struct {
		cmd  usecases.OpenContainerCommand
		want error
	}{
		"bad kind":            {cmd("n-sc", "BOX", "n-ds"), shared.ErrValidation},
		"unknown node":        {cmd("nope", "BAG", "n-ds"), ports.ErrNotFound},
		"not a sort center":   {cmd("n-ds", "BAG", "n-ds"), sortplan.ErrNotSortationCenter},
		"station not planned": {cmd("n-sc", "BAG", "n-other"), container.ErrNoSortPlanEntry},
		"no time zone":        {cmd("n-bare", "BAG", "n-ds"), shared.ErrValidation},
		"no plan":             {cmd("n-sc2", "BAG", "n-ds"), container.ErrNoSortPlanEntry},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			containerWorld(e)
			for _, n := range []network.NodeView{
				{ID: "n-ds", Type: network.DeliveryStation},
				{ID: "n-bare", Type: network.SortationCenter},
				{ID: "n-sc2", Type: network.SortationCenter, Timezone: "America/Sao_Paulo"},
			} {
				n.Operator, n.Status = network.OperatorNetwork, network.StatusActive
				e.must(e.store.Nodes().Save(e.ctx, n))
			}
			before := e.store.Counts()
			v, err := e.svc.OpenContainer(e.ctx, tc.cmd)
			if !errors.Is(err, tc.want) || v.ContainerID != "" || e.store.Counts() != before {
				t.Fatalf("err = %v, view %+v", err, v)
			}
		})
	}
}

func TestContainerScanCloseAndRead(t *testing.T) {
	e := newEnv(t)
	cageFilled(e)
	// A repeat scan is a no-op.
	v, err := e.svc.AddPackageToContainer(e.ctx, "container-1", "TN1")
	e.must(err)
	if v.PackageCount != 1 || v.State != "OPEN" || v.ClosedAt != nil {
		t.Fatalf("view = %+v", v)
	}
	second, err := openCage(e)
	e.must(err)
	if _, err := e.svc.AddPackageToContainer(e.ctx, second.ContainerID, "TN1"); !errors.Is(err, container.ErrPackageAlreadyContained) {
		t.Fatalf("other container: %v", err)
	}
	if _, err := e.svc.CloseContainer(e.ctx, second.ContainerID); !errors.Is(err, container.ErrContainerEmpty) {
		t.Fatalf("empty close: %v", err)
	}
	closed, err := e.svc.CloseContainer(e.ctx, "container-1")
	e.must(err)
	before := len(e.store.Outbox().Events())
	again, err := e.svc.CloseContainer(e.ctx, "container-1")
	e.must(err)
	got, err := e.svc.GetContainer(e.ctx, "container-1")
	e.must(err)
	if closed.State != "CLOSED" || again.ClosedAt == nil || got.PackageCount != 1 || len(e.store.Outbox().Events()) != before {
		t.Fatalf("closed %+v, again %+v, got %+v", closed, again, got)
	}
	if _, err := e.svc.GetContainer(e.ctx, "nope"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}
