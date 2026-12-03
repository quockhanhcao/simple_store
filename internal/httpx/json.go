package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const maxBodyBytes = 1 << 20

// encodes value as json and sends it with given status
// encodes into a buffer first, if fails, nothing sent
// the caller respond with 500
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes()) // no error handling: write error means client disconnect, no meaning writing it
	return nil
}

// read body with MaxBytesReader and DisallowUnknownFields
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var syntaxErr *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		var maxErr *http.MaxBytesError
		var invalidErr *json.InvalidUnmarshalError

		switch {
		case errors.As(err, &invalidErr):
			return err
		case errors.As(err, &syntaxErr):
			return BadRequest(fmt.Sprintf("Body contains badly-formed JSON (at character %d).", syntaxErr.Offset))
		case errors.Is(err, io.ErrUnexpectedEOF):
			return BadRequest("Body contains badly-formed JSON.")
		case errors.As(err, &typeErr):
			if typeErr.Field != "" {
				return BadRequest(fmt.Sprintf("Body contains an incorrect JSON type for field %q.", typeErr.Field))
			}
			return BadRequest(fmt.Sprintf("Body contains an incorrect JSON type (at character %d).", typeErr.Offset))
		case errors.Is(err, io.EOF):
			return BadRequest("Body must not be empty.")
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			return BadRequest("Body contains unknown field " + strings.TrimPrefix(err.Error(), "json: unknown field ") + ".")
		case errors.As(err, &maxErr):
			return BadRequest(fmt.Sprintf("Body must not be larger than %d bytes.", maxErr.Limit))
		default:
			return BadRequest("Body contains badly-formed JSON.")
		}
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return BadRequest("Body must only contain a single JSON object.")
	}
	return nil
}
