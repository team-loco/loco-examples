// Package rest reads and writes the JSON the services exchange over HTTP.
package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const maxBody = 64 << 10

// Error is an answer other than 2xx, with a message the caller may show.
type Error struct {
	Status  int    `json:"-"`
	Message string `json:"error"`
}

func (e *Error) Error() string { return fmt.Sprintf("%d: %s", e.Status, e.Message) }

func Errorf(status int, format string, args ...any) error {
	return &Error{Status: status, Message: fmt.Sprintf(format, args...)}
}

// Is reports whether err is an answer with the status.
func Is(err error, status int) bool {
	answer, ok := errors.AsType[*Error](err)
	return ok && answer.Status == status
}

// Handler answers with the JSON of what handle returns. An *Error keeps its status and message; any
// other error is logged and answered as 503, because the services fail only when a dependency does.
func Handler(handle func(r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := handle(r)
		if err == nil {
			write(r.Context(), w, http.StatusOK, body)
			return
		}
		answer, ok := errors.AsType[*Error](err)
		if !ok {
			slog.ErrorContext(r.Context(), "request failed", "route", r.Pattern, "error", err)
			answer = &Error{Status: http.StatusServiceUnavailable, Message: "temporarily unavailable, try again"}
		}
		write(r.Context(), w, answer.Status, answer)
	}
}

func write(ctx context.Context, w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.WarnContext(ctx, "write response", "error", err)
	}
}

// Decode reads a JSON request body and refuses fields the type does not have.
func Decode[T any](r *http.Request) (T, error) {
	var body T
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		return body, Errorf(http.StatusBadRequest, "invalid JSON body: %v", err)
	}
	return body, nil
}

// client passes the trace on to the service it calls.
var client = &http.Client{Timeout: 5 * time.Second, Transport: otelhttp.NewTransport(http.DefaultTransport)}

// Call sends body as JSON, or nothing when it is nil, and decodes the answer into a Response. An answer other than 2xx is an *Error.
func Call[Response any](ctx context.Context, method, url string, body any) (Response, error) {
	var response Response
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			return response, fmt.Errorf("encode request: %w", err)
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, url, &payload)
	if err != nil {
		return response, fmt.Errorf("create request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	answer, err := client.Do(request)
	if err != nil {
		return response, err
	}
	defer answer.Body.Close()
	if answer.StatusCode >= http.StatusMultipleChoices {
		failure := &Error{Status: answer.StatusCode, Message: answer.Status}
		// A body that is not ours leaves the status line as the message.
		_ = json.NewDecoder(io.LimitReader(answer.Body, maxBody)).Decode(failure)
		return response, failure
	}
	if err = json.NewDecoder(answer.Body).Decode(&response); err != nil {
		return response, fmt.Errorf("decode answer of %s %s: %w", method, url, err)
	}
	return response, nil
}
