package http_test

import (
	"strings"
	"testing"
)

func TestLoadContainerRoute(t *testing.T) {
	f := sortFixture(t)
	f.call("PUT", sortPath, sortBody)
	f.call("POST", "/containers", openCageBody)
	f.call("POST", "/containers/container-1/packages", `{"trackingNumber":"TN1"}`)
	if status, _, out := f.call("POST", "/loads", `{"departureId":"dep-1"}`); status != 201 || out["loadId"] != "load-1" {
		t.Fatalf("open load: %d %v", status, out)
	}
	for _, c := range []struct {
		path, body string
		status     int
		slug       string
	}{
		{"/loads/load-1/packages", `{"trackingNumber":"TN1"}`, 409, "package-already-contained"},
		{"/loads/load-1/containers", `{"containerId":"container-1"}`, 409, "illegal-transition"},
		{"/containers/container-1/closures", "", 200, ""},
		{"/loads/load-1/containers", `{"containerId":"nope"}`, 404, "not-found"},
		{"/loads/load-1/containers", `{"nope":1}`, 400, "malformed-request"},
	} {
		status, _, out := f.call("POST", c.path, c.body)
		if status != c.status || (c.slug != "" && slug(out) != c.slug) {
			t.Errorf("%s %s: %d %v", c.path, c.body, status, out)
		}
	}
	// A load without containers answers without the containerIds member.
	_, raw, out := f.call("POST", "/loads/load-1/packages", `{"trackingNumber":"TN9"}`)
	if _, has := out["containerIds"]; has || out["packageCount"] != float64(1) {
		t.Fatalf("add package: %v %v", out, raw)
	}
	status, _, out := f.call("POST", "/loads/load-1/containers", `{"containerId":"container-1"}`)
	ids, _ := out["containerIds"].([]any)
	if status != 200 || len(ids) != 1 || ids[0] != "container-1" || out["packageCount"] != float64(2) {
		t.Fatalf("load container: %d %v", status, out)
	}
	if _, _, got := f.call("GET", "/containers/container-1", ""); !strings.EqualFold(got["state"].(string), "LOADED") {
		t.Fatalf("container: %v", got)
	}
}
