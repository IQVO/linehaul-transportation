package features_test

import (
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
)

func registerContainerSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^the operator opens the cage "([^"]*)" at "([^"]*)" for station "([^"]*)"$`, w.openCage)
	sc.Step(`^the operator scans "([^"]*)" into the cage "([^"]*)"$`, w.scanIntoCage)
	sc.Step(`^the operator closes the cage "([^"]*)"$`, w.closeCage)
	sc.Step(`^the cage "([^"]*)" is "([^"]*)" with the manifest "([^"]*)"$`, w.cageIs)
}

func (w *world) openCage(alias, node, station string) error {
	w.run(func() error {
		v, err := w.svc.OpenContainer(w.ctx(), usecases.OpenContainerCommand{NodeID: node, Kind: "CAGE", DestinationStationNodeID: station})
		w.containers[alias] = v.ContainerID
		return err
	})
	return nil
}

func (w *world) scanIntoCage(tracking, alias string) error {
	w.run(func() error {
		_, err := w.svc.AddPackageToContainer(w.ctx(), w.containers[alias], tracking)
		return err
	})
	return nil
}

func (w *world) closeCage(alias string) error {
	w.run(func() error {
		_, err := w.svc.CloseContainer(w.ctx(), w.containers[alias])
		return err
	})
	return nil
}

func (w *world) cageIs(alias, state, manifest string) error {
	v, err := w.svc.GetContainer(w.ctx(), w.containers[alias])
	if err != nil {
		return err
	}
	if v.State != state || strings.Join(v.TrackingNumbers, ",") != manifest {
		return fmt.Errorf("container = %+v", v)
	}
	return nil
}
