package http_test

import (
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/network"
)

// sortFixture is a sortation center "n-a" with one departure, a second one and
// a delivery station.
func sortFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	save := func(id string, typ network.NodeType) {
		t.Helper()
		if err := f.store.Nodes().Save(t0Ctx, network.NodeView{ID: id, Type: typ, Timezone: "America/Sao_Paulo"}); err != nil {
			t.Fatal(err)
		}
	}
	save("n-a", network.SortationCenter)
	save("n-b", network.SortationCenter)
	save("n-ds", network.DeliveryStation)
	f.departure("dep-1", time.Hour, 5)
	return f
}

const (
	sortPath = "/sort-plans/n-a/2026-10-23"
	sortBody = `{"entries":[{"destinationStationNodeId":"n-ds","departureId":"dep-1","sortPosition":"A-1"}]}`
)

func TestSortPlanPublishAndGet(t *testing.T) {
	f := sortFixture(t)
	path, body := sortPath, sortBody

	status, _, out := f.call("GET", path, "")
	if status != 404 || slug(out) != "not-found" {
		t.Fatalf("get before publish: %d %v", status, out)
	}
	if status, _, out = f.call("PUT", path, body); status != 201 || out["revision"] != float64(1) {
		t.Fatalf("publish: %d %v", status, out)
	}
	if status, _, out = f.call("PUT", path, body); status != 200 || out["revision"] != float64(1) {
		t.Fatalf("same again: %d %v", status, out)
	}
	if status, _, out = f.call("PUT", path, `{"entries":[]}`); status != 200 || out["revision"] != float64(2) {
		t.Fatalf("replace: %d %v", status, out)
	}
	if status, _, out = f.call("GET", path, ""); status != 200 || out["nodeId"] != "n-a" || out["date"] != "2026-10-23" {
		t.Fatalf("get: %d %v", status, out)
	}
}

func TestSortPlanRefusals(t *testing.T) {
	f := sortFixture(t)
	path, body := sortPath, sortBody
	for _, c := range []struct {
		path, body string
		status     int
		slug       string
	}{
		{"/sort-plans/n-ds/2026-10-23", body, 422, "node-not-sortation-center"},
		{"/sort-plans/n-b/2026-10-23", body, 422, "departure-not-at-node"},
		{path, `{}`, 422, "validation-failed"},
		{path, `{"entries":1}`, 400, "malformed-request"},
	} {
		if status, _, out := f.call("PUT", c.path, c.body); status != c.status || slug(out) != c.slug {
			t.Errorf("%s %s: %d %v", c.path, c.body, status, out)
		}
	}
}
