package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

const maxBodyBytes = 1 << 20 // 1 MB

func Decode(w http.ResponseWriter, r *http.Request, dst any) error {
	if err := requireJSON(r); err != nil {
		return err
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		return decodeError(err)
	}

	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return BadRequest("request body must contain a single JSON object")
	}

	return nil
}

func requireJSON(r *http.Request) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return newError(415, "unsupported_media_type", "Content-Type must be application/json")
	}
	return nil
}

// decodeError to client readable fomart
func decodeError(err error) error {
	var (
		syntaxErr   *json.SyntaxError
		typeErr     *json.UnmarshalTypeError
		tooLargeErr *http.MaxBytesError
	)
	const unknownField = "json: unknown field "

	switch {
	case errors.Is(err, io.EOF): // no body at all
		return BadRequest("request body is empty")

	case errors.Is(err, io.ErrUnexpectedEOF): 
		return BadRequest("request body is not valid JSON")

	case errors.As(err, &syntaxErr):
		return BadRequest(fmt.Sprintf("invalid JSON at position %d", syntaxErr.Offset))

	case errors.As(err, &typeErr) && typeErr.Field == "": 
		return BadRequest("request body must be a JSON object")

	case errors.As(err, &typeErr): 
		return BadRequest(fmt.Sprintf("field %q must be of type %s", typeErr.Field, typeErr.Type))

	case strings.HasPrefix(err.Error(), unknownField):
		return BadRequest("unknown field " + strings.TrimPrefix(err.Error(), unknownField))

	case errors.As(err, &tooLargeErr):
		return newError(413, "payload_too_large",
			fmt.Sprintf("request body must not exceed %d bytes", tooLargeErr.Limit))

	default:
		return BadRequest("could not read request body")
	}
}


var uuidPattern = regexp.MustCompile(
	`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func PathUUID(r *http.Request, name string) (string, error) {
	value := r.PathValue(name)
	if !uuidPattern.MatchString(value) {
		return "", BadRequest(name + " must be a valid UUID")
	}
	return strings.ToLower(value), nil
}


func PathInt(r *http.Request, name string) (int, error) {
	value, err := strconv.Atoi(r.PathValue(name))
	if err != nil || value < 1 {
		return 0, BadRequest(name + " must be a positive integer")
	}
	return value, nil
}


func QueryString(r *http.Request, key string) string {
	return strings.TrimSpace(r.URL.Query().Get(key))
}


func QueryInt(r *http.Request, key string, fallback, lo, hi int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback, nil
	}

	value, err := strconv.Atoi(raw)
	if err != nil || value < lo || value > hi {
		return 0, BadRequest(fmt.Sprintf("%s must be a number between %d and %d", key, lo, hi))
	}
	return value, nil
}