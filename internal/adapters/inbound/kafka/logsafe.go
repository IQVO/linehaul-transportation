package kafka

import (
	"errors"
	"strings"

	"github.com/claudioed/linehaul-transportation/internal/application/errdesc"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// Event-derived values (CloudEvent ids, types, subjects, payload fields, decode
// and use-case errors) are external input: strip CR and LF before they reach a
// log attribute so a crafted event cannot forge a log line.

// sanitizeLog strips CR and LF from s before it is logged.
func sanitizeLog(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", "")
}

// sanitizeErr is sanitizeLog for an error's text ("" for a nil error).
func sanitizeErr(err error) string {
	if err == nil {
		return ""
	}
	return sanitizeLog(errdesc.Safe(err))
}

// errText is what a log line, a span or a dead-letter header may say about
// err. A validation error quotes payload values and a Postgres error quotes row
// values, so both are reduced to a fixed reason. errBadPayload errors are built
// without values (decodeData) and keep their text.
func errText(err error) string {
	var pgErr interface{ SQLState() string }
	switch {
	case errors.As(err, &pgErr):
		return "postgres error, SQLSTATE " + pgErr.SQLState()
	case errors.Is(err, shared.ErrValidation):
		return "event failed validation"
	default:
		return sanitizeErr(err)
	}
}
