package kafka_test

import (
	"context"
	"errors"
	"testing"

	segmentio "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	outboundkafka "github.com/claudioed/linehaul-transportation/internal/adapters/outbound/kafka"
	"github.com/claudioed/linehaul-transportation/internal/application/outbox"
)

type spanCaptureWriter struct{ sent []segmentio.Message }

func (c *spanCaptureWriter) WriteMessages(_ context.Context, msgs ...segmentio.Message) error {
	c.sent = append(c.sent, msgs...)
	return errors.New("broker down")
}

func TestRelaySinkStartsOneProducerSpanPerMessage(t *testing.T) {
	tp, prop := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() { otel.SetTracerProvider(tp); otel.SetTextMapPropagator(prop) })
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	otel.SetTextMapPropagator(propagation.TraceContext{})

	const stored = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	w := &spanCaptureWriter{}
	msg := outbox.Message{Topic: "t", Headers: []outbox.Header{{Key: "traceparent", Value: stored}}}
	if err := outboundkafka.NewRelaySinkWithWriter(w).Send(t.Context(), msg, msg); err == nil {
		t.Fatal("want the write error")
	}

	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("spans = %d, want 2", len(spans))
	}
	for i, s := range spans {
		if s.SpanKind() != trace.SpanKindProducer || s.Name() != "t publish" || s.Status().Code != codes.Error {
			t.Errorf("span = %v %q %v", s.SpanKind(), s.Name(), s.Status())
		}
		if got := s.Parent().SpanID().String(); got != "00f067aa0ba902b7" {
			t.Errorf("parent = %s, want the stored span", got)
		}
		headers := w.sent[i].Headers
		want := "00-4bf92f3577b34da6a3ce929d0e0e4736-" + s.SpanContext().SpanID().String() + "-01"
		if len(headers) != 1 || string(headers[0].Value) != want {
			t.Errorf("headers = %v, want traceparent %s", headers, want)
		}
	}
}
