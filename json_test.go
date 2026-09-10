package loader

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJSONWritesExactUTF8Response(t *testing.T) {
	w := httptest.NewRecorder()
	err := JSON(w, http.StatusCreated, map[string]string{"message": "你好"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := w.Code, http.StatusCreated; got != want {
		t.Fatalf("status = %d, want %d", got, want)
	}
	if got, want := w.Header().Get("Content-Type"), "application/json; charset=utf-8"; got != want {
		t.Fatalf("Content-Type = %q, want %q", got, want)
	}
	if got, want := w.Body.String(), "{\"message\":\"你好\"}\n"; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

func TestJSONMarshalFailureWritesNothing(t *testing.T) {
	w := httptest.NewRecorder()
	err := JSON(w, http.StatusOK, make(chan int))
	if err == nil {
		t.Fatal("JSON returned nil error")
	}
	if w.Body.Len() != 0 {
		t.Fatalf("body length = %d, want 0", w.Body.Len())
	}
	if got := w.Header().Get("Content-Type"); got != "" {
		t.Fatalf("Content-Type = %q, want empty", got)
	}
}

func TestJSONSizeBoundaryIncludesNewline(t *testing.T) {
	t.Run("exact limit", func(t *testing.T) {
		w := httptest.NewRecorder()
		if err := JSON(w, http.StatusOK, strings.Repeat("a", MaxJSONBytes-3)); err != nil {
			t.Fatal(err)
		}
		if got := w.Body.Len(); got != MaxJSONBytes {
			t.Fatalf("body length = %d, want %d", got, MaxJSONBytes)
		}
	})

	t.Run("one byte over", func(t *testing.T) {
		w := httptest.NewRecorder()
		err := JSON(w, http.StatusOK, strings.Repeat("a", MaxJSONBytes-2))
		if !errors.Is(err, ErrResponseTooLarge) {
			t.Fatalf("error = %v, want ErrResponseTooLarge", err)
		}
		if w.Body.Len() != 0 || w.Header().Get("Content-Type") != "" {
			t.Fatal("oversized response wrote partial output")
		}
	})
}

func TestJSONRejectsInvalidStatusesWithoutOutput(t *testing.T) {
	for _, status := range []int{199, 204, 205, 300, 399, 600} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			w := httptest.NewRecorder()
			err := JSON(w, status, map[string]bool{"ok": true})
			if !errors.Is(err, ErrInvalidStatus) {
				t.Fatalf("error = %v, want ErrInvalidStatus", err)
			}
			if w.Body.Len() != 0 || w.Header().Get("Content-Type") != "" {
				t.Fatal("invalid status wrote partial output")
			}
		})
	}
}

func TestDecodeJSONAcceptsApplicationJSONWithCharset(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{\"message\":\"你好\"}"))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	var dst struct {
		Message string `json:"message"`
	}
	if err := DecodeJSON(req, &dst); err != nil {
		t.Fatal(err)
	}
	if got, want := dst.Message, "你好"; got != want {
		t.Fatalf("message = %q, want %q", got, want)
	}
}

func TestDecodeJSONRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		want        error
	}{
		{"missing media type", "", `{}`, ErrUnsupportedMediaType},
		{"wrong media type", "text/plain", `{}`, ErrUnsupportedMediaType},
		{"near match media type", "application/json-patch+json", `{}`, ErrUnsupportedMediaType},
		{"malformed media type", "application/json; charset", `{}`, ErrUnsupportedMediaType},
		{"unknown field", "application/json", `{"message":"hi","extra":true}`, ErrInvalidJSON},
		{"multiple values", "application/json", `{"message":"hi"} {"message":"bye"}`, ErrInvalidJSON},
		{"invalid json", "application/json", `{`, ErrInvalidJSON},
		{"empty body", "application/json", ``, ErrInvalidJSON},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			var dst struct {
				Message string `json:"message"`
			}
			err := DecodeJSON(req, &dst)
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestDecodeJSONSizeBoundary(t *testing.T) {
	t.Run("exact limit", func(t *testing.T) {
		body := "{\"message\":\"" + strings.Repeat("a", MaxJSONBytes-14) + "\"}"
		if len(body) != MaxJSONBytes {
			t.Fatalf("test body length = %d", len(body))
		}
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		var dst struct {
			Message string `json:"message"`
		}
		if err := DecodeJSON(req, &dst); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("one byte over", func(t *testing.T) {
		body := "{\"message\":\"" + strings.Repeat("a", MaxJSONBytes-13) + "\"}"
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		var dst struct {
			Message string `json:"message"`
		}
		err := DecodeJSON(req, &dst)
		if !errors.Is(err, ErrRequestTooLarge) {
			t.Fatalf("error = %v, want ErrRequestTooLarge", err)
		}
	})
}
