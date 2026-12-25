package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	ce "github.com/cloudevents/sdk-go/v2/event"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// describeDecodeErr says why a message could not be decoded without quoting
// any of it: decoder errors carry payload text, which may hold personal data.
func describeDecodeErr(err error) string {
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		return fmt.Sprintf("invalid JSON at byte %d", syntax.Offset)
	}
	var mismatch *json.UnmarshalTypeError
	if errors.As(err, &mismatch) {
		return fmt.Sprintf("field %q is not a %s", sanitizeLog(mismatch.Field), mismatch.Type)
	}
	var invalid ce.ValidationError
	if errors.As(err, &invalid) {
		attrs := make([]string, 0, len(invalid))
		for attr := range invalid {
			attrs = append(attrs, sanitizeLog(attr))
		}
		slices.Sort(attrs)
		return "invalid attributes: " + strings.Join(attrs, ", ")
	}
	return "undecodable"
}

// markRejected errors the consumer span of a message that is committed past.
func markRejected(ctx context.Context, why string) {
	trace.SpanFromContext(ctx).SetStatus(codes.Error, why)
}
