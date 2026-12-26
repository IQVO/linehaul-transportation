package http_test

import "testing"

const openCageBody = `{"nodeId":"n-a","kind":"CAGE","destinationStationNodeId":"n-ds"}`

func TestContainerRoutes(t *testing.T) {
	f := sortFixture(t)
	if status, _, out := f.call("POST", "/containers", openCageBody); status != 409 || slug(out) != "no-sort-plan-entry" {
		t.Fatalf("open without a plan: %d %v", status, out)
	}
	f.call("PUT", sortPath, sortBody)
	for _, id := range []string{"container-2", "container-3"} {
		// The refused open above consumed container-1.
		if status, _, out := f.call("POST", "/containers", openCageBody); status != 201 || out["containerId"] != id || out["state"] != "OPEN" {
			t.Fatalf("open: %d %v", status, out)
		}
	}
	for _, c := range []struct {
		method, path, body string
		status             int
		slug               string
	}{
		{"POST", "/containers/container-2/closures", "", 409, "container-empty"},
		{"POST", "/containers/container-2/packages", `{"trackingNumber":"TN1"}`, 200, ""},
		{"POST", "/containers/container-3/packages", `{"trackingNumber":"TN1"}`, 409, "package-already-contained"},
		{"POST", "/containers/container-2/closures", "", 200, ""},
		{"POST", "/containers/container-2/closures", "", 200, ""},
		{"POST", "/containers/container-2/packages", `{"trackingNumber":"TN2"}`, 409, "illegal-transition"},
		{"GET", "/containers/container-2", "", 200, ""},
		{"GET", "/containers/nope", "", 404, "not-found"},
		{"POST", "/containers", `{"nope":1}`, 400, "malformed-request"},
		{"POST", "/containers/container-2/packages", `[`, 400, "malformed-request"},
		{"POST", "/containers", `{}`, 422, "validation-failed"},
	} {
		status, _, out := f.call(c.method, c.path, c.body)
		if status != c.status || (c.slug != "" && slug(out) != c.slug) {
			t.Errorf("%s %s %s: %d %v", c.method, c.path, c.body, status, out)
		}
	}
}
