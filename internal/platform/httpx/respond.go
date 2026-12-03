package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/RonG305/auth-service/internal/platform/errs"
)

func OK(w http.ResponseWriter, data any) { 
	writeJSON(w, http.StatusOK, data) 
}
func Created(w http.ResponseWriter, data any) { 
	writeJSON(w, http.StatusCreated, data) 
}
func NoContent(w http.ResponseWriter) { 
	w.WriteHeader(http.StatusNoContent) 
	} 
func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	if data == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(data); err != nil {
		slog.Error("httpx: encode response", "err", err) // headers already sent
	}
}


type APIError struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *APIError) Error() string { 
	return e.Code + ": " + e.Message 
}

func newError(status int, code, message string) *APIError {
	return &APIError{
		Status: status, 
		Code: code, 
		Message: message,
	}
}

func BadRequest(msg string) *APIError{ 
	return newError(400, "bad_request", msg) 
}

func Unauthorized(msg string) *APIError { 
	return newError(401, "unauthorized", msg) 
}


func Forbidden() *APIError {
	return newError(403, "forbidden", "you do not have permission to do this")
}

func NotFound(resource string) *APIError { 
	return newError(404, "not_found", resource+" not found") 
}


func Conflict(msg string) *APIError  { 
	return newError(409, "conflict", msg) 
}


func TooManyRequests() *APIError {
	return newError(429, "too_many_requests", "too many attempts, try again later")
}

func Internal() *APIError { 
	return newError(500, "internal_error", "something went wrong") 
}

func Validation(fields map[string]string) *APIError {
	e := newError(422, "validation_failed", "some fields are invalid")
	e.Fields = fields
	return e
}


func Error(w http.ResponseWriter, r *http.Request, err error) {
	apiErr := toAPIError(r, err)
	if apiErr == nil {
		return // client disconnected; nothing to send
	}
	writeJSON(w, apiErr.Status, map[string]*APIError{"error": apiErr})
}


func toAPIError(r *http.Request, err error) *APIError {
	var apiErr *APIError

	switch {
	case errors.As(err, &apiErr):
		return apiErr

	case errors.Is(err, errs.NotFound):
		return NotFound("resource")

	case errors.Is(err, errs.Conflict):
		return Conflict("resource already exists")

	case errors.Is(err, errs.Invalid), errors.Is(err, errs.Reference):
		return newError(422, "invalid_value", "a value was rejected")

	case errors.Is(err, context.Canceled):
		slog.Debug("httpx: client disconnected", "path", r.URL.Path)
		return nil

	default:
		slog.Error("httpx: unhandled error", "method", r.Method, "path", r.URL.Path, "err", err)
		return Internal()
	}
}
