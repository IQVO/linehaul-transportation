//go:build integration

package kafka_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	kafkago "github.com/segmentio/kafka-go"
	"github.com/testcontainers/testcontainers-go"
	tckafka "github.com/testcontainers/testcontainers-go/modules/kafka"

	"github.com/claudioed/linehaul-transportation/internal/adapters/inbound/kafka"
	"github.com/claudioed/linehaul-transportation/internal/adapters/kafka/wire"
	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/clock"
	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/ids"
	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/postgres"
	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
	"github.com/claudioed/linehaul-transportation/internal/testing/pgtest"
)

// A consumer group that joins while its topic does not exist yet must pick the
// topic up once it appears, without a restart (ADR 0019). All three consumers
// (node-topology, order-sourcing, shipping-and-tracking) start BEFORE their
// topics exist; the topics and one valid event each appear afterwards; every
// consumer must apply its event.
//
// The broker here has topic auto-creation DISABLED and the group coordinator
// is bootstrapped BEFORE the consumers start. Both matter:
//
//   - On an auto-creating broker (the shared kafkatest one) the consumer's own
//     offset/metadata round trips create the topic, so the missing-topic window
//     never exists.
//   - On a fresh cluster the FIRST group join fails for several seconds with
//     "Group Coordinator Not Available" while the internal offsets topic
//     bootstraps; a topic appearing inside that window beats the first
//     SUCCESSFUL join and masks the defect. Bootstrapping the coordinator with a
//     throwaway group makes the consumers' joins succeed immediately, while
//     their topics are still missing: kafka-go's leader then assigns no
//     partitions and, with WatchPartitionChanges off, nothing rebalances when
//     the topic comes into being.

// startBrokerNoAutoCreate starts a broker private to this test with
// auto.create.topics.enable=false.
func startBrokerNoAutoCreate(ctx context.Context, t *testing.T) []string {
	t.Helper()
	container, err := tckafka.Run(ctx, "confluentinc/confluent-local:7.6.1",
		tckafka.WithClusterID(fmt.Sprintf("linehaul-topic-wait-itest-%d", time.Now().UnixNano())),
		testcontainers.WithEnv(map[string]string{"KAFKA_AUTO_CREATE_TOPICS_ENABLE": "false"}),
	)
	if err != nil {
		t.Fatalf("start Kafka container: %v", err)
	}
	t.Cleanup(func() {
		if err := testcontainers.TerminateContainer(container); err != nil {
			t.Errorf("terminate Kafka container: %v", err)
		}
	})
	brokers, err := container.Brokers(ctx)
	if err != nil {
		t.Fatalf("resolve Kafka brokers: %v", err)
	}
	for i, b := range brokers {
		if host, port, err := net.SplitHostPort(b); err == nil && (host == "localhost" || host == "") {
			brokers[i] = net.JoinHostPort("127.0.0.1", port)
		}
	}
	return brokers
}

// createTopic creates a one-partition topic and waits for its leader.
func createTopic(t *testing.T, brokers []string, topic string) {
	t.Helper()
	conn, err := kafkago.Dial("tcp", brokers[0])
	if err != nil {
		t.Fatalf("dial broker: %v", err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.CreateTopics(kafkago.TopicConfig{Topic: topic, NumPartitions: 1, ReplicationFactor: 1}); err != nil {
		t.Fatalf("create topic %s: %v", topic, err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if parts, err := conn.ReadPartitions(topic); err == nil && len(parts) == 1 && parts[0].Leader.ID != 0 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("topic %s never got a leader", topic)
}

func publishOne(ctx context.Context, t *testing.T, brokers []string, topic string, value []byte) {
	t.Helper()
	w := &kafkago.Writer{RequiredAcks: kafkago.RequireOne, Addr: kafkago.TCP(brokers...), Topic: topic}
	defer func() { _ = w.Close() }()
	var err error
	for attempt := 0; attempt < 20; attempt++ {
		if err = w.WriteMessages(ctx, kafkago.Message{Key: []byte("k"), Value: value}); err == nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("publish to %s: %v", topic, err)
}

// bootstrapGroupCoordinator joins a throwaway group on a throwaway topic and
// commits one offset, so the cluster's group coordinator is fully up before the
// consumers under test start (see the file comment).
func bootstrapGroupCoordinator(ctx context.Context, t *testing.T, brokers []string) {
	t.Helper()
	topic := fmt.Sprintf("bootstrap.itest-%d", time.Now().UnixNano())
	createTopic(t, brokers, topic)
	publishOne(ctx, t, brokers, topic, []byte("bootstrap"))
	r := kafkago.NewReader(kafkago.ReaderConfig{Brokers: brokers, Topic: topic, GroupID: topic + "-group", StartOffset: kafkago.FirstOffset})
	defer func() { _ = r.Close() }()
	m, err := r.FetchMessage(ctx)
	if err != nil {
		t.Fatalf("bootstrap reader: %v", err)
	}
	if err := r.CommitMessages(ctx, m); err != nil {
		t.Fatalf("bootstrap commit: %v", err)
	}
}

// TestConsumersPickUpTopicsCreatedAfterStart is the red-first evidence for the
// topic-existence wait (ADR 0019): on a fresh cluster the three consumed topics
// do not exist yet, and kafka-go's readers joined against the missing topics and
// stayed silent.
func TestConsumersPickUpTopicsCreatedAfterStart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	brokers := startBrokerNoAutoCreate(ctx, t)
	bootstrapGroupCoordinator(ctx, t, brokers)
	pool := pgtest.NewPool(t)
	svc := usecases.New(usecases.Deps{
		UoW: postgres.NewUnitOfWork(pool), Departures: postgres.NewDepartureRepo(pool), Schedules: postgres.NewScheduleRepo(pool),
		Loads: postgres.NewLoadRepo(pool), Nodes: postgres.NewNodeViewRepo(pool), Lanes: postgres.NewLaneViewRepo(pool),
		Volumes: postgres.NewVolumeRepo(pool), Destinations: postgres.NewPackageDestinationRepo(pool), Inbox: postgres.NewProcessedEventRepo(pool),
		Outbox: postgres.NewEventOutbox(postgres.NewOutboxRepo(pool), wire.Encoder{NewID: uuid.NewString}),
		Clock:  clock.System{}, IDs: ids.UUID{},
	})

	// No createTopic here on purpose: none of the three topics may exist when
	// its consumer starts.
	consumers := kafka.NewConsumers(brokers, kafka.Groups{NodeTopology: "itest-late-node", OrderSourcing: "itest-late-order", Shipping: "itest-late-ship"},
		svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	runCtx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	for _, c := range consumers {
		wg.Add(1)
		go func() { defer wg.Done(); _ = c.Run(runCtx) }()
	}
	t.Cleanup(func() {
		stop()
		wg.Wait()
		for _, c := range consumers {
			_ = c.Close()
		}
	})

	// Leave the consumers alone against the missing topics: the group joins
	// succeed (the coordinator is up) and assign nothing.
	time.Sleep(3 * time.Second)

	events := []struct {
		topic, id string
		msg       []byte
	}{
		{kafka.NodeTopologyTopic, "ev-late-node", producerEvent(t, kafka.TypeNodeRegistered, "ev-late-node", map[string]any{
			"nodeId": "fc-late", "nodeType": "FULFILLMENT_CENTER", "operator": "VENDOR", "timezone": "UTC"}).Value},
		{kafka.OrderSourcingTopic, "ev-late-order", producerEvent(t, kafka.TypeCancelled, "ev-late-order", map[string]any{"assignmentId": "as-late"}).Value},
		{kafka.ShippingTopic, "ev-late-ship", producerEvent(t, kafka.TypeLabelIssued, "ev-late-ship", map[string]any{
			"assignmentId": "as-late", "trackingNumber": "TRK-LATE"}).Value},
	}
	for _, e := range events {
		createTopic(t, brokers, e.topic)
		publishOne(ctx, t, brokers, e.topic, e.msg)
	}

	for i, e := range events {
		processed := func() bool {
			var n int
			if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM processed_events WHERE event_id = $1`, e.id).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n == 1
		}
		if !waitUntil(processed) {
			t.Errorf("%s picked its topic up after it appeared: %s not processed within 60s", consumers[i].Name, e.id)
		}
	}
}

// waitUntil polls cond until it holds or 60 s pass.
func waitUntil(cond func() bool) bool {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return cond()
}
