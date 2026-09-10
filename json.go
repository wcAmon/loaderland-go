package loader

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
)

// JSON writes value as a compact UTF-8 JSON response followed by a newline.
// It accepts 2xx statuses except 204 and 205, and error statuses from 400
// through 599. Validation and marshaling happen before any response output.
func JSON(w http.ResponseWriter, status int, value any) error {
	if !validJSONStatus(status) {
		return fmt.Errorf("%w: %d", ErrInvalidStatus, status)
	}

	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("marshal JSON: %w", err)
	}
	if len(data)+1 > MaxJSONBytes {
		return fmt.Errorf("%w: %d bytes", ErrResponseTooLarge, len(data)+1)
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("%w: %v", ErrWriteResponse, err)
	}
	return nil
}

func validJSONStatus(status int) bool {
	return (status >= 200 && status <= 299 && status != http.StatusNoContent && status != http.StatusResetContent) ||
		(status >= 400 && status <= 599)
}

// DecodeJSON decodes one application/json request value into dst. It rejects
// bodies larger than MaxJSONBytes, unknown struct fields, and trailing values.
func DecodeJSON(r *http.Request, dst any) error {
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" || hasNonCharsetParameter(params) {
		return ErrUnsupportedMediaType
	}

	data, err := io.ReadAll(io.LimitReader(r.Body, MaxJSONBytes+1))
	if err != nil {
		return fmt.Errorf("%w: read body: %v", ErrInvalidJSON, err)
	}
	if len(data) > MaxJSONBytes {
		return fmt.Errorf("%w: at least %d bytes", ErrRequestTooLarge, len(data))
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("%w: multiple values", ErrInvalidJSON)
		}
		return fmt.Errorf("%w: trailing data: %v", ErrInvalidJSON, err)
	}
	return nil
}

func hasNonCharsetParameter(params map[string]string) bool {
	for key := range params {
		if key != "charset" {
			return true
		}
	}
	return false
}
