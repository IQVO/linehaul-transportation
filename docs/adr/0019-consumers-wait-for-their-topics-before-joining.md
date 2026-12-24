# ADR 0019: the consumers wait for their topic before joining their group

## Status

Accepted (2026-12-13). Narrows nothing and changes no contract: the topics, the groups, the CloudEvents envelope, the
dead-letter topics and the environment contract are as they were. No earlier ADR in this repository recorded the limit
below, so there is no status note on an older record. (`runbook.md` and `troubleshooting.md` said a consumed topic that was
not written yet is "an empty topic, auto-created by the first writer"; that is true only on a broker with auto-creation
on, and they are corrected in the same change.)

## Context

`cmd/api` runs three Kafka group consumers (ADR 0003), all built by one factory, `newConsumer`:

| Consumer | Topic | Group (env) | Topic is created by |
| --- | --- | --- | --- |
| node-topology consumer | `retailnetwork.node-topology.events` (`NodeTopologyTopic`) | `NODE_TOPOLOGY_CONSUMER_GROUP` | node-topology's first write |
| order-sourcing consumer | `retailnetwork.order-sourcing.events` (`OrderSourcingTopic`) | `ORDER_SOURCING_CONSUMER_GROUP` | order-sourcing's first write |
| shipping-and-tracking consumer | `retailnetwork.shipping-and-tracking.events` (`ShippingTopic`) | `SHIPPING_AND_TRACKING_CONSUMER_GROUP` | shipping-and-tracking's first write |

Fleet convention: the producing writer creates its topic, this service never does. On a fresh cluster with
`auto.create.topics.enable=false` a consumer can therefore start before its topic exists.

Verified for this decision on kafka-go v0.4.51 and `confluentinc/confluent-local:7.6.1` with
`auto.create.topics.enable=false`:

- `kafkago.NewReader` starts the consumer-group join at **construction**, not at the first fetch. (The comment on
  `readerConfig` said construction "never blocks startup", which is true and beside the point: the join is what matters,
  and it starts there.)
- kafka-go's group leader tolerates a missing topic and returns a generation with **empty assignments**.
- `WatchPartitionChanges` is off by default (and on these readers), so nothing triggers a rebalance when the topic later
  appears: the heartbeat keeps the empty generation alive and the consumer stays silent until the process restarts. Nodes,
  lanes, assignments and tracking numbers never reach the local copy although the topic fills up.

The red-first test, `TestConsumersPickUpTopicsCreatedAfterStart`
(`internal/adapters/inbound/kafka/topic_wait_integration_test.go`), covers all three consumers at once and reproduces it
on unmodified `develop`: the consumers start before their topics exist, the topics are created and one valid event
published to each 3 s later, and none of the three applies its event:

```text
node-topology consumer picked its topic up after it appeared: ev-late-node not processed within 60s
order-sourcing consumer picked its topic up after it appeared: ev-late-order not processed within 60s
shipping-and-tracking consumer picked its topic up after it appeared: ev-late-ship not processed within 60s
```

Two near-misses hide the defect on other setups:

- On a broker with `auto.create.topics.enable=true` (the shared `kafkatest` broker of the other integration tests) the
  consumer's own offset/metadata round trips create the topic, so the missing-topic window never exists.
- On a fresh cluster the FIRST group join fails for several seconds with `Group Coordinator Not Available` while the
  internal offsets topic bootstraps; a topic appearing inside that window beats the first successful join. The test
  therefore uses its own broker with auto-creation off and bootstraps the group coordinator with a throwaway group first.

### Which `NewReader` sites are sites

| Site | Joins a group? | Decision |
| --- | --- | --- |
| `internal/adapters/inbound/kafka/consumer.go` `newConsumer` (called three times by `NewConsumers`) | yes, one group each | wait + lazy reader: one site, three consumers |
| `internal/testing/kafkatest/kafkatest.go` `ReadN` | no: `Partition: 0`, no `GroupID` | test helper, not a site |

That is every `NewReader` in the repository. The partition reader of the test helper has no group, so there is no join to
defer, and it is left as it is.

## Decision

1. `Consumer.Run` waits before its group joins: a `topicWait` polls the broker metadata (`kafkago.Client.Metadata` with
   the explicit topic) until the consumer's topic exists with a leader. Each of the three consumers waits for its own
   topic only; they run in separate goroutines, so one missing topic never holds back another.
2. The reader is built **after** the wait (`lazyReader`), once, from the same `readerConfig` as before. `newConsumer` no
   longer calls `kafkago.NewReader`. A `Reader` injected on the struct (unit tests) is used as-is. `Close` before `Run`,
   or during the wait, releases no reader and returns nil.
3. Wait semantics: capped exponential backoff (250 ms doubling to 5 s), **no upper bound**, one INFO log per ~10 s naming
   the missing topic, and a cancelled context ends the wait. `Run` then returns the context error, the same answer the
   consume loop gives when it is cancelled (the composition root's worker supervision already treats that as the stop). A
   probe error (broker down at boot) is retried exactly like a missing topic.
4. Topics stay **out of `/readyz`**: readiness is still a Postgres ping and a Kafka broker check. The wait lives in the
   consumer startup path only.
5. The probe never creates a topic. Each poll uses a FRESH `kafkago.Transport` (a shared transport serves metadata from
   its cached cluster layout and keeps answering "does not exist" after the topic appeared); the transport's cache is
   populated only by its own all-topics discovery request, so the probe observes the cluster without creating anything.
6. No new environment variable, no chart change, no contract change.

## Consequences

- A fresh cluster converges on its own: each producer's first event creates its topic, the wait ends, the group joins and
  the local copy fills. No pod restart.
- A Kafka outage at boot no longer ends a consumer with `failed to dial`: the wait retries (logging at most every ~10 s)
  while `/readyz` reports the broker down. A broker going away AFTER a successful start is unchanged: the loop's own
  transient-fetch handling applies.
- The same gap exists on every other kafka-go group consumer in the fleet; each repository carries its own local copy of
  this wait (no shared module).

## Out of scope

- Any `/readyz` change.
- kafka-go's `WatchPartitionChanges` as the alternative: it triggers rebalances for every partition event, a broader
  behavioural change than waiting once at startup, and it was not verified against this defect.
- Topic creation by the service.
