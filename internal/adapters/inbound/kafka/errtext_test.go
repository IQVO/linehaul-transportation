package kafka

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	ce "github.com/cloudevents/sdk-go/v2/event"
	"github.com/jackc/pgx/v5/pgconn"
	kafkago "github.com/segmentio/kafka-go"

	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// Validation and Postgres errors quote values: the log, the span and the
// dead-letter headers must not.
func TestFailedEvent_ErrorTextCarriesNoValues(t *testing.T) {
	for name, cause := range map[string]error{
		"validation": shared.Invalid("nodeId %q is not a valid id", "s3cret"),
		"postgres":   fmt.Errorf("save: %w", &pgconn.PgError{Code: "22P02", Message: `invalid input: "s3cret"`}),
	} {
		recorder := recordConsumeSpans(t)
		var logs bytes.Buffer
		dlq := &dlqCapture{}
		c := &Consumer{
			Name: "probe", Topic: "t", DLQ: dlq, DeadLetterInvalid: true,
			Logger:   slog.New(slog.NewJSONHandler(&logs, nil)),
			Handlers: map[string]HandlerFunc{probeType: func(context.Context, ce.Event) error { return cause }},
		}
		loop := consumeLoop{handle: c.handleTraced, logger: c.Logger, maxAttempts: 2,
			deadLetter: func(ctx context.Context, m kafkago.Message, cause error) error {
				return publishDeadLetter(ctx, c.DLQ, "t.dlq", m, cause)
			}}
		msg := kafkago.Message{Topic: "t", Value: cloudEvent(t, probeType, "e1", map[string]any{})}
		if err := loop.handleWithDeadLetter(t.Context(), RetryPolicy{Initial: 1}.withDefaults(), sleepCtx, msg); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		telemetry := logs.String()
		for _, s := range recorder.Ended() {
			telemetry += fmt.Sprint(" ", s.Status().Description, s.Events())
		}
		for _, h := range dlq.sent[0].Headers {
			telemetry += " " + string(h.Value)
		}
		if strings.Contains(telemetry, "s3cret") {
			t.Errorf("%s: value leaked: %s", name, telemetry)
		}
	}
}
