// Package producespan starts the producer span of one published Kafka message
// and writes its W3C trace context into the message headers.
package producespan

import (
	"context"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "linehaul-transportation/kafka/producer"

// carrier adapts a message's headers to propagation.TextMapCarrier.
type carrier struct{ msg *kafkago.Message }

func (c carrier) Get(key string) string {
	for _, h := range c.msg.Headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

// Set replaces the header in place, or appends it.
func (c carrier) Set(key, value string) {
	for i, h := range c.msg.Headers {
		if h.Key == key {
			c.msg.Headers[i].Value = []byte(value)
			return
		}
	}
	c.msg.Headers = append(c.msg.Headers, kafkago.Header{Key: key, Value: []byte(value)})
}

func (c carrier) Keys() []string {
	keys := make([]string, 0, len(c.msg.Headers))
	for _, h := range c.msg.Headers {
		keys = append(keys, h.Key)
	}
	return keys
}

// Stored returns ctx with the trace context msg already carries (the one the
// outbox stored at write time) as the parent; ctx's own span stays when msg
// carries none.
func Stored(ctx context.Context, msg *kafkago.Message) context.Context {
	return otel.GetTextMapPropagator().Extract(ctx, carrier{msg})
}

// Start starts the "<topic> publish" span as a child of ctx, replaces msg's
// trace headers with it and returns the func that ends the span with the
// write's outcome. The caller must own msg.Headers' backing array.
func Start(ctx context.Context, msg *kafkago.Message) func(error) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, msg.Topic+" publish",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			semconv.MessagingSystemKafka,
			semconv.MessagingDestinationName(msg.Topic),
			semconv.MessagingOperationName("publish"),
		),
	)
	otel.GetTextMapPropagator().Inject(ctx, carrier{msg})
	return func(err error) {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "publish failed")
		}
		span.End()
	}
}
