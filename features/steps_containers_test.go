package features_test

import (
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
	"github.com/claudioed/linehaul-transportation/internal/domain/load"
)

func registerContainerSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^the operator opens the cage "([^"]*)" at "([^"]*)" for station "([^"]*)"$`, w.openCage)
	sc.Step(`^the operator scans "([^"]*)" into the cage "([^"]*)"$`, w.scanIntoCage)
	sc.Step(`^the operator closes the cage "([^"]*)"$`, w.closeCage)
	sc.Step(`^the cage "([^"]*)" is "([^"]*)" with the manifest "([^"]*)"$`, w.cageIs)
	sc.Step(`^a closed cage "([^"]*)" at "([^"]*)" for station "([^"]*)" with "([^"]*)"$`, w.closedCage)
	sc.Step(`^the operator loads the cage "([^"]*)" onto the load "([^"]*)"$`, w.loadCage)
	sc.Step(`^a line-haul departure "([^"]*)" today from "([^"]*)" to "([^"]*)" with room for (\d+)$`, w.linehaulWithRoom)
	sc.Step(`^the load "([^"]*)" lists the packages "([^"]*)" from the cages "([^"]*)"$`, w.loadLists)
	sc.Step(`^the departure "([^"]*)" has (\d+) packages booked$`, w.booked)
	sc.Step(`^the last LoadDeparted of "([^"]*)" lists "([^"]*)"$`, w.departedWithManifest)
}

func (w *world) closedCage(alias, node, station, packages string) error {
	v, err := w.svc.OpenContainer(w.ctx(), usecases.OpenContainerCommand{NodeID: node, Kind: "CAGE", DestinationStationNodeID: station})
	if err != nil {
		return err
	}
	w.containers[alias] = v.ContainerID
	for _, tn := range strings.Split(packages, ",") {
		if _, err := w.svc.AddPackageToContainer(w.ctx(), v.ContainerID, tn); err != nil {
			return err
		}
	}
	_, err = w.svc.CloseContainer(w.ctx(), v.ContainerID)
	return err
}

func (w *world) loadCage(cage, loadAlias string) {
	w.run(func() error {
		_, err := w.svc.LoadContainer(w.ctx(), w.loadID(loadAlias), w.containers[cage])
		return err
	})
}

func (w *world) loadLists(alias, packages, cages string) error {
	l, err := w.store.Loads().Get(w.ctx(), load.ID(w.loadID(alias)))
	if err != nil {
		return err
	}
	var ids []string
	for _, c := range strings.FieldsFunc(cages, func(r rune) bool { return r == ',' }) {
		ids = append(ids, w.containers[c])
	}
	s := l.Snapshot()
	if strings.Join(s.TrackingNumbers, ",") != packages || strings.Join(s.ContainerIDs, ",") != strings.Join(ids, ",") {
		return fmt.Errorf("load holds %v from %v", s.TrackingNumbers, s.ContainerIDs)
	}
	return nil
}

func (w *world) booked(dep string, n int) error {
	d, err := w.svc.GetDeparture(w.ctx(), w.depID(dep))
	if err != nil {
		return err
	}
	if d.BookedPackages != n {
		return fmt.Errorf("departure %s has %d booked, want %d", dep, d.BookedPackages, n)
	}
	return nil
}

func (w *world) departedWithManifest(alias, packages string) error {
	for _, ev := range w.store.Outbox().Events() {
		if e, ok := ev.(load.LoadDeparted); ok && string(e.LoadID) == w.loadID(alias) {
			if got := strings.Join(e.TrackingNumbers, ","); got != packages {
				return fmt.Errorf("LoadDeparted lists %s", got)
			}
			return nil
		}
	}
	return fmt.Errorf("no LoadDeparted for load %s", alias)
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
