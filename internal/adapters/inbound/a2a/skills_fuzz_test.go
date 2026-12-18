package a2a

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/memory"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
)

// propAnswer runs one message through the executor body and returns the envelope of the reply.
func propAnswer(t *testing.T, deps Deps, text string) envelope {
	t.Helper()
	msg := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(text))
	ev := answer(context.Background(), deps, &a2asrv.ExecutorContext{Message: msg})
	reply, ok := ev.(*a2a.Message)
	if !ok || len(reply.Parts) != 2 {
		t.Fatalf("reply = %T, want a message with a data part and a text part", ev)
	}
	data, ok := reply.Parts[0].Content.(a2a.Data)
	if !ok {
		t.Fatalf("first reply part is %T, want data", reply.Parts[0].Content)
	}
	env, ok := data.Value.(envelope)
	if !ok {
		t.Fatalf("reply data is %T, want the envelope", data.Value)
	}
	return env
}

// FuzzAnswerRawSkillRequest: any text in the first message part gets an answer that is either a
// result or a problem, never both and never neither; a problem is a request-shape (400) or
// validation (422) or not-found (404) answer, never an internal error (500), and nothing panics.
func FuzzAnswerRawSkillRequest(f *testing.F) {
	for _, s := range []string{
		`{"skill":"list_departures"}`, `{"skill":"list_departures","arguments":{"limit":2}}`, `{"skill":"get_departure","arguments":{"departureId":"dep-1"}}`,
		`{"skill":"get_departure","arguments":{"departureId":"nope"}}`, `{"skill":"get_departure","arguments":{}}`, `{"skill":"x"}`,
		`{}`, ``, `[]`, `null`, `{"skill":"list_departures","arguments":{"limitt":1}}`, `{"skill":"list_departures","arguments":null}`, `{}}`,
		`{"skill":"list_departures"}}`, `{"skill":"get_departure","arguments":{}}}`, `{"skill":"list_departures"} {}`,
	} {
		f.Add(s)
	}
	deps := propDeps(f)
	f.Fuzz(func(t *testing.T, text string) {
		env := propAnswer(t, deps, text)
		hasData := env.Data.Departure != nil || env.Data.Departures != nil
		if hasData == (env.Problem != nil) {
			t.Fatalf("answer to %q has data=%v and problem=%v, want exactly one", text, hasData, env.Problem != nil)
		}
		// not one JSON document (a stray closing bracket, a second value): a request-shape refusal
		if !json.Valid([]byte(text)) && strings.TrimSpace(text) != "" && (env.Problem == nil || env.Problem.Status != 400) {
			t.Fatalf("answer to the malformed request %q is %+v, want a 400 problem", text, env)
		}
		if env.Problem != nil && !slices.Contains([]int{400, 404, 422}, env.Problem.Status) {
			t.Fatalf("answer to %q is the problem %d %s: %s", text, env.Problem.Status, env.Problem.Type, env.Problem.Detail)
		}
	})
}

// FuzzAnswerListDeparturesArguments: well-formed list_departures arguments of any text/limit give a
// 422 for a limit outside 0..1000 or an unparsable instant, else a list that respects the limit and
// the origin/destination filters.
func FuzzAnswerListDeparturesArguments(f *testing.F) {
	f.Add("n-a", "n-b", "2026-10-24T12:00:00Z", "", 2)
	f.Add("", "", "", "", 0)
	f.Add("", "", "tomorrow", "", 1)
	f.Add("", "", "", "", 1001)
	deps := propDeps(f)
	f.Fuzz(func(t *testing.T, origin, dest, from, to string, limit int) {
		raw, err := json.Marshal(map[string]any{"skill": skillListDepartures, "arguments": map[string]any{
			"origin": origin, "destination": dest, "from": from, "to": to, "limit": limit,
		}})
		if err != nil {
			t.Skip()
		}
		propCheckListAnswer(t, propAnswer(t, deps, string(raw)), origin, dest, limit, propInstantErr(from) != nil || propInstantErr(to) != nil)
	})
}

func propCheckListAnswer(t *testing.T, env envelope, origin, dest string, limit int, badInstant bool) {
	t.Helper()
	if limit < 0 || limit > 1000 || badInstant {
		if env.Problem == nil || env.Problem.Status != 422 {
			t.Fatalf("invalid arguments (limit %d, bad instant %v) answered %+v", limit, badInstant, env)
		}
		return
	}
	if env.Problem != nil {
		if env.Problem.Status != 422 { // only from-after-to may still be refused here
			t.Fatalf("valid arguments answered the problem %+v", env.Problem)
		}
		return
	}
	list := env.Data.Departures
	if list == nil || (limit > 0 && len(list.Departures) > limit) {
		t.Fatalf("list = %+v for limit %d", list, limit)
	}
	propCheckFilters(t, list.Departures, origin, dest)
}

func propCheckFilters(t *testing.T, got []departureDTO, origin, dest string) {
	t.Helper()
	for _, d := range got {
		if (origin != "" && d.OriginNodeID != origin) || (dest != "" && d.DestinationNodeID != dest) {
			t.Fatalf("departure %+v escapes the filters %q -> %q", d, origin, dest)
		}
	}
}

// propInstantErr is the error an optional RFC 3339 argument gives ("" is absent, so none).
func propInstantErr(s string) error {
	if s == "" {
		return nil
	}
	_, err := time.Parse(time.RFC3339, s)
	return err
}

// propDeps is a read service over a store seeded like the unit tests' (testing.F cannot be given to
// seededStore, which wants a *testing.T).
func propDeps(tb testing.TB) Deps {
	tb.Helper()
	store := memory.NewStore()
	for _, s := range []struct {
		id, dest string
		in       time.Duration
	}{{"dep-1", "n-b", time.Hour}, {"dep-2", "n-c", 2 * time.Hour}, {"dep-3", "n-b", 3 * time.Hour}} {
		d, _, err := departure.Schedule(departure.Spec{
			ID: departure.ID(s.id), LaneID: "lane-1", Kind: departure.KindLinehaul, OriginNodeID: "n-a", DestinationNodeID: s.dest,
			OriginType: network.SortationCenter, DestinationType: network.SortationCenter,
			CutoffAt: now.Add(s.in), DepartsAt: now.Add(s.in), ArrivesAt: now.Add(s.in + time.Hour), CapacityPackages: 5,
		}, true, now)
		if err != nil {
			tb.Fatal(err)
		}
		if err := store.Departures().Save(context.Background(), d); err != nil {
			tb.Fatal(err)
		}
	}
	return depsOver(store)
}
