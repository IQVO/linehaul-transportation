package features_test

import (
	"fmt"

	"github.com/cucumber/godog"
)

func registerMisrouteSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^the label of "([^"]*)" names the station "([^"]*)"$`, w.labelNames)
	sc.Step(`^(\d+) misroutes are recorded$`, w.misroutesRecorded)
}

func (w *world) labelNames(tracking, station string) error {
	return w.store.Destinations().Save(w.ctx(), tracking, station)
}

func (w *world) misroutesRecorded(n int) error {
	if got := w.store.Counts().Misroutes; got != n {
		return fmt.Errorf("%d misroutes recorded, want %d", got, n)
	}
	return nil
}
