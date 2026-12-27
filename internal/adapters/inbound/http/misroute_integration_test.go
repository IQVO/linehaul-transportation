//go:build integration

package http_test

import (
	"context"
	"encoding/json"
	nethttp "net/http"
	"testing"
	"time"

	inbound "github.com/claudioed/linehaul-transportation/internal/adapters/inbound/http"
	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/postgres"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

// seedSortCentre stores the sortation center n-a, a package of station ds-2, a
// departure dep-1 to n-b and a plan of today sending ds-1 and ds-2 to dep-2.
func (d dbAPI) seedSortCentre() {
	d.t.Helper()
	ctx := context.Background()
	d.seed("dep-1")
	d.seed("dep-2")
	if err := postgres.NewNodeViewRepo(d.pool).Save(ctx, network.NodeView{ID: "n-a", Type: network.SortationCenter, Timezone: "UTC", Status: network.StatusActive}); err != nil {
		d.t.Fatal(err)
	}
	if err := postgres.NewPackageDestinationRepo(d.pool).Save(ctx, "TN1", "ds-2"); err != nil {
		d.t.Fatal(err)
	}
	now := time.Now().UTC()
	// The departures of seed leave in an hour, which may be tomorrow's date.
	for _, date := range []string{now.Format(time.DateOnly), now.Add(time.Hour).Format(time.DateOnly)} {
		plan, err := sortplan.Restore(sortplan.Snapshot{NodeID: "n-a", Date: date, Revision: 1, Entries: []sortplan.Entry{
			{StationNodeID: "ds-1", DepartureID: "dep-1", SortPosition: "A-1"},
			{StationNodeID: "ds-2", DepartureID: "dep-2", SortPosition: "A-2"},
		}})
		if err != nil {
			d.t.Fatal(err)
		}
		repo := postgres.NewSortPlanRepo(d.pool)
		if _, err := repo.Get(ctx, "n-a", date); err == nil {
			continue
		}
		if err := repo.Save(ctx, plan); err != nil {
			d.t.Fatal(err)
		}
	}
}

func (d dbAPI) created(path, body, key, field string) string {
	d.t.Helper()
	r := d.do("POST", path, body, key)
	var out map[string]any
	if err := json.Unmarshal([]byte(r.raw), &out); err != nil || r.status != nethttp.StatusCreated {
		d.t.Fatalf("POST %s = %d %s", path, r.status, r.raw)
	}
	id, _ := out[field].(string)
	return id
}

// assertRecordedOnce sends the same misrouted scan twice under one key: the 409
// is stored, its misroute and event are committed once.
func (d dbAPI) assertRecordedOnce(path, key string) {
	d.t.Helper()
	first := d.do("POST", path, `{"trackingNumber":"TN1"}`, key)
	again := d.do("POST", path, `{"trackingNumber":"TN1"}`, key)
	if first.status != nethttp.StatusConflict || first.slug() != "package-misrouted" {
		d.t.Fatalf("scan = %d %s, want 409 package-misrouted", first.status, first.raw)
	}
	if again.status != first.status || again.raw != first.raw || again.header.Get(inbound.IdempotencyReplayedHeader) != "true" {
		d.t.Fatalf("repeat = %d %s, want the stored 409", again.status, again.raw)
	}
	rows := d.count(`SELECT count(*) FROM misroutes`)
	events := d.count(`SELECT count(*) FROM outbox_events WHERE event_type LIKE '%.misroute.PackageMisrouted'`)
	if rows != 1 || events != 1 {
		d.t.Fatalf("misroutes %d, events %d, want 1 and 1", rows, events)
	}
}

func TestAWrongCageScanIsRecordedOnce(t *testing.T) {
	d := newDBAPI(t)
	d.seedSortCentre()
	id := d.created("/containers", `{"nodeId":"n-a","kind":"CAGE","destinationStationNodeId":"ds-1"}`, "open", "containerId")
	d.assertRecordedOnce("/containers/"+id+"/packages", "scan")
	if n := d.count(`SELECT count(*) FROM container_packages`); n != 0 {
		t.Fatalf("container packages = %d, want 0", n)
	}
}

func TestAWrongDepartureScanIsRecordedOnce(t *testing.T) {
	d := newDBAPI(t)
	d.seedSortCentre()
	id := d.created("/loads", loadBody("dep-1"), "open", "loadId")
	d.assertRecordedOnce("/loads/"+id+"/packages", "scan")
	if n := d.count(`SELECT count(*) FROM load_packages`); n != 0 {
		t.Fatalf("load packages = %d, want 0", n)
	}
	if n := d.count(`SELECT booked_packages FROM departures WHERE id = 'dep-1'`); n != 0 {
		t.Fatalf("booked = %d, want 0", n)
	}
}
