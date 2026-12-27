package http

import (
	"errors"
	"net/http"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/container"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/load"
	"github.com/claudioed/linehaul-transportation/internal/domain/misroute"
	"github.com/claudioed/linehaul-transportation/internal/domain/schedule"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

// problemBaseURI is the namespace of this service's RFC 7807 `type` URIs.
const problemBaseURI = "https://retailnetwork.example/problems/"

// errMalformedRequest marks a body or parameter the adapter itself rejects
// (bad JSON, unknown field, wrong type).
var errMalformedRequest = errors.New("request body is not valid JSON for this operation")

// errTooLarge marks a request body above maxBodyBytes (413 request-body-too-large).
var errTooLarge = errors.New("request body is too large")

// problem is the fixed (status, slug, title) of one error category; the
// detail comes from the error at write time.
type problem struct {
	status int
	slug   string
	title  string
}

var internalProblem = problem{http.StatusInternalServerError, "internal-error", "Internal server error"}

// Problems the idempotency middleware writes itself, before any use case runs.
var (
	idempotencyKeyRequired = problem{http.StatusBadRequest, "idempotency-key-required", "Idempotency-Key header is required"}
	idempotencyKeyInvalid  = problem{http.StatusBadRequest, "idempotency-key-invalid", "Idempotency-Key is invalid"}
	idempotencyKeyReused   = problem{http.StatusConflict, "idempotency-key-reused", "Idempotency-Key was already used with a different request"}
)

// Problems of the paged collection GET (fleet REST guideline sections 3 and 4).
var (
	invalidLimit          = problem{http.StatusBadRequest, "invalid-limit", "Invalid limit"}
	invalidCursor         = problem{http.StatusBadRequest, "invalid-cursor", "Invalid cursor"}
	unknownQueryParameter = problem{http.StatusBadRequest, "unknown-query-parameter", "Unknown query parameter"}
)

// problemCatalogue maps every typed error to its problem, in match order (the
// specific errors before the general ErrValidation / ErrIllegalTransition).
// Slugs and statuses are the table of ADR 0002.
//
// replay is the replay class of the problem (replay_class.go, ADR 0015): what the
// Idempotency-Key middleware does with the answer. Every entry declares one; the
// reason of each is in the class table of ADR 0015.
var problemCatalogue = []struct {
	err    error
	p      problem
	replay replayClass
}{
	{errMalformedRequest, problem{http.StatusBadRequest, "malformed-request", "Malformed request"}, replayFinal},
	{errTooLarge, problem{http.StatusRequestEntityTooLarge, "request-body-too-large", "Request body is too large"}, replayFinal},
	{ports.ErrNotFound, problem{http.StatusNotFound, "not-found", "Not found"}, replayRetryable},
	{departure.ErrInvalidDepartureTimes, problem{http.StatusUnprocessableEntity, "invalid-departure-times", "Departure times are invalid"}, replayFinal},
	{schedule.ErrOverlappingSlots, problem{http.StatusUnprocessableEntity, "overlapping-slots", "Slots of a lane overlap"}, replayFinal},
	{sortplan.ErrNotSortationCenter, problem{http.StatusUnprocessableEntity, "node-not-sortation-center", "Node is not a sortation center"}, replayRetryable},
	{sortplan.ErrDepartureNotAtNode, problem{http.StatusUnprocessableEntity, "departure-not-at-node", "Departure is not at the node"}, replayRetryable},
	{shared.ErrValidation, problem{http.StatusUnprocessableEntity, "validation-failed", "Validation failed"}, replayFinal},
	{departure.ErrDepartureFull, problem{http.StatusConflict, "departure-full", "Departure is full"}, replayRetryable},
	{departure.ErrLaneClosed, problem{http.StatusConflict, "lane-closed", "Lane is closed"}, replayRetryable},
	{departure.ErrDepartureClosed, problem{http.StatusConflict, "departure-closed", "Departure is closed"}, replayRetryable},
	{load.ErrPackageAlreadyLoaded, problem{http.StatusConflict, "package-already-loaded", "Package is already on an active load"}, replayRetryable},
	{load.ErrLoadOverCapacity, problem{http.StatusConflict, "load-over-capacity", "Load is over capacity"}, replayFinal},
	{load.ErrLoadAlreadyExists, problem{http.StatusConflict, "load-already-exists", "The departure already has a load"}, replayFinal},
	{container.ErrNoSortPlanEntry, problem{http.StatusConflict, "no-sort-plan-entry", "No sort plan entry for the station"}, replayRetryable},
	{container.ErrPackageAlreadyContained, problem{http.StatusConflict, "package-already-contained", "Package is already in an active container"}, replayRetryable},
	{container.ErrContainerEmpty, problem{http.StatusConflict, "container-empty", "Container is empty"}, replayRetryable},
	{container.ErrDestinationMismatch, problem{http.StatusConflict, "container-destination-mismatch", "The load does not serve the container's station"}, replayRetryable},
	{misroute.ErrPackageMisrouted, problem{http.StatusConflict, "package-misrouted", "Package is misrouted"}, replayOutcome},
	{shared.ErrIllegalTransition, problem{http.StatusConflict, "illegal-transition", "Illegal state transition"}, replayRetryable},
	{ports.ErrConcurrentUpdate, problem{http.StatusConflict, "concurrent-update", "The resource was modified by another request; re-fetch it and retry"}, replayRetryable},
}

// problemError is an error that already carries its problem (the adapter's own
// 400s for the paged collection).
type problemError struct {
	p      problem
	detail string
}

func (e problemError) Error() string { return e.detail }

// problemFor returns the problem of the first catalogue entry err matches,
// or the internal-error problem.
func problemFor(err error) problem {
	var pe problemError
	if errors.As(err, &pe) {
		return pe.p
	}
	for _, entry := range problemCatalogue {
		if errors.Is(err, entry.err) {
			return entry.p
		}
	}
	return internalProblem
}

// replayOf returns the replay class of the first catalogue entry err matches:
// the class is read from the same entry as its problem. An error the catalogue
// does not know (an unmapped 5xx) and the adapter's own paged-GET problems, which
// no keyed route answers, have none.
func replayOf(err error) replayClass {
	var pe problemError
	if errors.As(err, &pe) {
		return replayUnset
	}
	for _, entry := range problemCatalogue {
		if errors.Is(err, entry.err) {
			return entry.replay
		}
	}
	return replayUnset
}
