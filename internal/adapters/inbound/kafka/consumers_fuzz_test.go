package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"
	"pgregory.net/rapid"

	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/memory"
	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
)

// propDLQ is a dead-letter writer that never fails, like a healthy DLQ topic.
type propDLQ struct{}

func (propDLQ) WriteMessages(context.Context, ...kafkago.Message) error { return nil }
func (propDLQ) Close() error                                            { return nil }

// propConsumer is one consumer over a memory-backed service that handles every consumed type, wired
// the way NewConsumers wires the real ones (DeadLetterInvalid with a DLQ).
func propConsumer() (*Consumer, *memory.Store) {
	store := memory.NewStore()
	svc := usecases.New(usecases.Deps{
		UoW: store.UnitOfWork(), Departures: store.Departures(), Schedules: store.Schedules(), Loads: store.Loads(),
		Nodes: store.Nodes(), Lanes: store.Lanes(), Volumes: store.Volumes(), Destinations: store.Destinations(), Inbox: store.Inbox(), Outbox: store.Outbox(),
		Clock: memory.NewClock(time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)), IDs: &memory.SequentialIDs{},
	})
	handlers := map[string]HandlerFunc{}
	for _, h := range []map[string]HandlerFunc{NodeTopologyHandlers(svc), OrderSourcingHandlers(svc), ShippingHandlers(svc)} {
		for typ, fn := range h {
			handlers[typ] = fn
		}
	}
	return &Consumer{Name: "fuzz", Topic: "t", Handlers: handlers, Logger: quietLogger(), DLQ: propDLQ{}, DeadLetterInvalid: true}, store
}

var propConsumedTypes = []string{
	TypeNodeRegistered, TypeProfileDeclared, TypeNodeActivated, TypeNodeSuspended, TypeNodeRetired, TypeLaneOpened, TypeLaneClosed,
	TypeReleased, TypeReassigned, TypeLocked, TypeCancelled, TypeLabelIssued, TypeLabelVoided,
	"com.retailnetwork.logistics.somebody-else.thing.Unrelated",
}

// FuzzConsumersHandleEventData: a valid CloudEvents 1.0 envelope of any consumed type around ANY
// data payload never panics, and the outcome is nil (applied or skipped) or a classified poison
// message (dead-lettered at once). Any other error would be a transient failure that retries a
// message that can never succeed.
func FuzzConsumersHandleEventData(f *testing.F) {
	f.Add(uint8(0), "ev-1", []byte(`{"nodeId":"fc-1","nodeType":"FULFILLMENT_CENTER","operator":"VENDOR","timezone":"America/Sao_Paulo"}`))
	f.Add(uint8(1), "ev-2", []byte(`{"nodeId":"fc-1","profileRevision":1,"timezone":"UTC","operatingHoursByDay":{"monday":{"start":"06:00","end":"22:00"}},"cutoffs":[{"localTime":"18:00","maxOrders":5}],"throughputCap":{"value":3,"timeUnit":"HOUR"}}`))
	f.Add(uint8(5), "ev-3", []byte(`{"laneId":"ln-1","originNodeId":"fc-1","destinationNodeId":"sc-1","mode":"GROUND","nominalTransitMinutes":120}`))
	f.Add(uint8(9), "ev-4", []byte(`{"assignmentId":"as-1","orderId":"or-1","groupNo":1,"nodeId":"fc-1","pickupDepartureId":"dep-1"}`))
	f.Add(uint8(11), "ev-5", []byte(`{"assignmentId":"as-1","trackingNumber":"TN1"}`))
	f.Add(uint8(7), "ev-6", []byte(`null`))
	f.Add(uint8(8), "", []byte(`{"assignmentId":"\u0000"}`))
	f.Fuzz(func(t *testing.T, typeIdx uint8, id string, data []byte) {
		c, _ := propConsumer()
		env := map[string]any{
			"specversion": "1.0", "id": id, "source": "/fuzz", "type": propConsumedTypes[int(typeIdx)%len(propConsumedTypes)],
			"time": "2026-10-23T12:00:00Z", "datacontenttype": "application/json",
		}
		if json.Valid(data) {
			env["data"] = json.RawMessage(data)
		} else {
			env["data"] = string(data)
		}
		raw, err := json.Marshal(env)
		if err != nil {
			t.Skip()
		}
		if err := c.HandleMessage(context.Background(), raw); err != nil && !errors.Is(err, errPoison) {
			t.Fatalf("HandleMessage returned the transient-looking error %v for data %q", err, data)
		}
	})
}

// FuzzConsumersHandleRawMessage: any bytes on a topic never panic a consumer and are never
// returned as an error (a non-CloudEvent is logged and skipped).
func FuzzConsumersHandleRawMessage(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`not json`))
	f.Add([]byte{0x00, 0xff, '{'})
	f.Add([]byte(`{"specversion":"1.0","id":"x","source":"/s","type":"com.retailnetwork.logistics.node-topology.node.NodeActivated","data":"nodeId"}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		c, _ := propConsumer()
		if err := c.HandleMessage(context.Background(), raw); err != nil && !errors.Is(err, errPoison) {
			t.Fatalf("HandleMessage returned %v for raw %q", err, raw)
		}
	})
}

// propEvent is one order-sourcing or shipping event on the assignment "as-1".
type propEvent struct {
	typ  string
	data map[string]any
}

func propEventGen() *rapid.Generator[propEvent] {
	return rapid.Custom(func(t *rapid.T) propEvent {
		dep := rapid.SampledFrom([]string{"dep-1", "dep-2", "dep-3"}).Draw(t, "dep")
		tn := rapid.SampledFrom([]string{"TN1", "TN2"}).Draw(t, "tn")
		facts := map[string]any{"assignmentId": "as-1", "orderId": "or-1", "groupNo": 1, "nodeId": "fc-1", "pickupDepartureId": dep}
		switch rapid.IntRange(0, 5).Draw(t, "kind") {
		case 0:
			facts["releaseNo"] = rapid.IntRange(1, 3).Draw(t, "releaseNo")
			return propEvent{TypeReleased, facts}
		case 1:
			return propEvent{TypeReassigned, map[string]any{"assignmentId": "as-1", "toNodeId": rapid.SampledFrom([]string{"fc-1", "fc-2"}).Draw(t, "to")}}
		case 2:
			return propEvent{TypeLocked, facts}
		case 3:
			return propEvent{TypeCancelled, map[string]any{"assignmentId": "as-1"}}
		case 4:
			return propEvent{TypeLabelIssued, map[string]any{"assignmentId": "as-1", "trackingNumber": tn}}
		}
		return propEvent{TypeLabelVoided, map[string]any{"trackingNumber": tn}}
	})
}

func propSend(t *rapid.T, c *Consumer, i int, e propEvent) {
	env := map[string]any{
		"specversion": "1.0", "id": fmt.Sprintf("ev-%d", i), "source": "/fuzz", "type": e.typ,
		"time": "2026-10-23T12:00:00Z", "datacontenttype": "application/json", "data": e.data,
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.HandleMessage(context.Background(), raw); err != nil {
		t.Fatalf("event %d (%s): %v", i, e.typ, err)
	}
}

// TestConsumersPropRedeliveryIsIdempotent: Kafka is at-least-once. Delivering every event twice in
// a row, and then the whole stream once more, leaves the store exactly as a single delivery does
// (same rows, same versions, same outbox) because the inbox ignores a seen event id.
func TestConsumersPropRedeliveryIsIdempotent(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		events := rapid.SliceOfN(propEventGen(), 1, 10).Draw(t, "events")
		once, onceStore := propConsumer()
		many, manyStore := propConsumer()
		for i, e := range events {
			propSend(t, once, i, e)
			propSend(t, many, i, e)
			propSend(t, many, i, e)
		}
		for i, e := range events {
			propSend(t, many, i, e)
		}
		if a, b := onceStore.Counts(), manyStore.Counts(); a != b {
			t.Fatalf("redelivery changed the store: once %+v, redelivered %+v", a, b)
		}
		va, ea := onceStore.Volumes().Get(context.Background(), "as-1")
		vb, eb := manyStore.Volumes().Get(context.Background(), "as-1")
		if (ea == nil) != (eb == nil) || (ea == nil && va.Snapshot().State != vb.Snapshot().State) {
			t.Fatalf("redelivery changed the assignment: %v/%v", va, vb)
		}
	})
}
