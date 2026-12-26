package kafka

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	ce "github.com/cloudevents/sdk-go/v2/event"
	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

type dlqCapture struct{ sent []kafkago.Message }

func (d *dlqCapture) WriteMessages(_ context.Context, msgs ...kafkago.Message) error {
	d.sent = append(d.sent, msgs...)
	return nil
}
func (d *dlqCapture) Close() error { return nil }

func recordConsumeSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	tp, prop := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() { otel.SetTracerProvider(tp); otel.SetTextMapPropagator(prop) })
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	return recorder
}

// A payload that cannot be decoded is dead-lettered on the failed attempt's
// trace, and none of it reaches the log, the span or the x-dlq-error header.
func TestDeadLetterKeepsTheTraceAndNeverQuotesThePayload(t *testing.T) {
	recorder := recordConsumeSpans(t)
	var logs bytes.Buffer
	dlq := &dlqCapture{}
	var publishCtx trace.SpanContext
	c := &Consumer{
		Name: "probe", Topic: "t", DLQ: dlq, DeadLetterInvalid: true,
		Logger: slog.New(slog.NewJSONHandler(&logs, nil)),
		Handlers: map[string]HandlerFunc{probeType: func(_ context.Context, e ce.Event) error {
			_, err := decodeData[struct {
				Count int `json:"count"`
			}](e)
			return err
		}},
	}
	msg := kafkago.Message{Topic: "t", Value: cloudEvent(t, probeType, "e1", map[string]any{"count": "jane@example.test"})}
	loop := consumeLoop{handle: c.handleTraced, logger: c.Logger, maxAttempts: 2,
		deadLetter: func(ctx context.Context, m kafkago.Message, cause error) error {
			publishCtx = trace.SpanContextFromContext(ctx)
			return publishDeadLetter(ctx, c.DLQ, "t.dlq", m, cause)
		}}
	if err := loop.handleWithDeadLetter(t.Context(), RetryPolicy{}.withDefaults(), sleepCtx, msg); err != nil {
		t.Fatal(err)
	}

	spans := recorder.Ended()
	if len(spans) != 2 || spans[0].SpanKind() != trace.SpanKindConsumer || spans[1].SpanKind() != trace.SpanKindProducer {
		t.Fatalf("spans = %v, want consumer then producer", spans)
	}
	consumed := spans[0].SpanContext()
	if publishCtx.SpanID() != consumed.SpanID() || spans[1].Parent().SpanID() != consumed.SpanID() {
		t.Error("the dead-letter publish is not on the failed consume span")
	}
	leaked := logs.String() + spans[0].Status().Description
	for _, e := range spans[0].Events() {
		for _, a := range e.Attributes {
			leaked += a.Value.String()
		}
	}
	for _, h := range dlq.sent[0].Headers {
		leaked += string(h.Value)
	}
	if strings.Contains(leaked, "jane@") {
		t.Errorf("payload text leaked: %s", leaked)
	}
}

func TestSkippedMessageErrorsTheSpanWithoutQuotingIt(t *testing.T) {
	recorder := recordConsumeSpans(t)
	var logs bytes.Buffer
	c := &Consumer{Name: "probe", Topic: "t", Logger: slog.New(slog.NewJSONHandler(&logs, nil))}

	err := c.handleTraced(t.Context(), kafkago.Message{Value: []byte(`{"specversion":"1.0","time":"jane@example.test"}`)})
	if err != nil {
		t.Fatalf("err = %v, want the message skipped", err)
	}
	if spans := recorder.Ended(); len(spans) != 1 || spans[0].Status().Code != codes.Error {
		t.Errorf("spans = %v, want one errored span", spans)
	}
	if strings.Contains(logs.String(), "jane@") {
		t.Errorf("payload text leaked: %s", logs.String())
	}
}
