package hostcall

import (
	"bytes"
	"encoding/json"
	"errors"
	loader "loader.land/sdk"
	"strings"
	"testing"
)

func TestCallEnvelopeAndABI(t *testing.T) {
	for _, reply := range []string{`{}`, `null`, `{"ok":null,"value":{},"error":null}`, `{"ok":true,"value":{},"error":null,"extra":1}`, `{"ok":true,"ok":true,"value":{},"error":null}`, `{"ok":true,"value":{"a":1,"\u0061":2},"error":null}`, `{"ok":true,"value":{},"error":{}}`, `{"ok":false,"value":null,"error":{"code":null,"message":"x"}}`, `{"ok":false,"value":null,"error":{"code":"x","message":"x","extra":1}}`, `{"ok":true,"value":{},"error":null} {}`, "\xff"} {
		t.Run(reply, func(t *testing.T) {
			_, err := callWith(func(req, resp []byte) (int32, error) { return int32(copy(resp, reply)), nil }, "identity.current", json.RawMessage(`{}`))
			if !errors.Is(err, loader.ErrInvalidABI) {
				t.Fatalf("got %v", err)
			}
		})
	}
	for _, n := range []int32{-1, -4, 0, 1048577, 2147483647} {
		_, err := callWith(func(req, resp []byte) (int32, error) {
			if len(resp) != 1048576 {
				t.Fatal(len(resp))
			}
			return n, nil
		}, "identity.current", json.RawMessage(`{}`))
		if !errors.Is(err, loader.ErrInvalidABI) {
			t.Fatal(n, err)
		}
	}
}
func TestDomainErrorsNeverRetry(t *testing.T) {
	for code, want := range map[string]error{"capability_denied": loader.ErrCapabilityDenied, "not_found": loader.ErrNotFound, "conflict": loader.ErrConflict, "quota_exceeded": loader.ErrQuotaExceeded, "call_limit": loader.ErrHostCallLimit, "deadline": loader.ErrDeadline, "invalid_request": nil, "unauthenticated": nil, "internal": nil, "future": nil} {
		calls := 0
		_, err := callWith(func(req, resp []byte) (int32, error) {
			calls++
			return int32(copy(resp, `{"ok":false,"value":null,"error":{"code":"`+code+`","message":"failed"}}`)), nil
		}, "identity.current", json.RawMessage(`{}`))
		var he *loader.HostError
		if !errors.As(err, &he) || he.Code != code || calls != 1 {
			t.Fatal(code, err, calls)
		}
		if want != nil && !errors.Is(err, want) {
			t.Fatal(code, err)
		}
		if errors.Is(err, loader.ErrInvalidABI) || errors.Is(err, loader.ErrHostUnavailable) {
			t.Fatal(code, err)
		}
	}
}
func TestRequestBoundBeforeInvocation(t *testing.T) {
	called := false
	_, err := callWith(func(req, resp []byte) (int32, error) { called = true; return 0, nil }, "x", json.RawMessage(`"`+strings.Repeat("x", 65536)+`"`))
	var he *loader.HostError
	if !errors.As(err, &he) || he.Code != "invalid_request" || called {
		t.Fatal(err, called)
	}
}
func TestStrictValues(t *testing.T) {
	for _, v := range []string{`{"nested":[null,true,1e999,{"/":"世界"}]}`, `null`, `[]`} {
		if !ValidJSON([]byte(v)) {
			t.Fatal(v)
		}
	}
	for _, v := range []string{`{"x":{"a":1,"\u0061":2}}`, `[1,]`, `{} {}`, string([]byte{34, 255, 34})} {
		if ValidJSON([]byte(v)) {
			t.Fatal(v)
		}
	}
}
func TestSuccessCopied(t *testing.T) {
	var buffer []byte
	value, err := callWith(func(req, resp []byte) (int32, error) {
		if !bytes.Equal(req, []byte(`{"op":"identity.current","payload":{}}`)) {
			t.Fatal(string(req))
		}
		buffer = resp
		return int32(copy(resp, `{"ok":true,"value":{"yes":true},"error":null}`)), nil
	}, "identity.current", json.RawMessage(`{}`))
	clear(buffer)
	if err != nil || string(value) != `{"yes":true}` {
		t.Fatal(string(value), err)
	}
}

func TestResponseBoundAndStrictErrorFields(t *testing.T) {
	for _, reply := range []string{`{"ok":false,"value":null,"error":{"code":"","message":""}}`, `{"ok":false,"value":null,"error":{"code":"x","message":null}}`, `{"ok":false,"value":null,"error":{"code":"x","message":"x","message":"y"}}`, `{"ok":true,"value":null,"error":null}`, `{"OK":true,"value":{},"error":null}`, `{"ok":"true","value":{},"error":null}`} {
		_, err := callWith(func(req, resp []byte) (int32, error) { return int32(copy(resp, reply)), nil }, "identity.current", struct{}{})
		if !errors.Is(err, loader.ErrInvalidABI) {
			t.Fatal(reply, err)
		}
	}
	response := `{"ok":true,"value":"` + strings.Repeat("x", MaxResponse-len(`{"ok":true,"value":"","error":null}`)) + `","error":null}`
	_, err := callWith(func(req, resp []byte) (int32, error) { return int32(copy(resp, response)), nil }, "identity.current", struct{}{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWriteRequestPreservesRawJSON(t *testing.T) {
	values := []string{`"` + strings.Repeat("<>&", 1000) + `"`, ` {"<\u003e&  ":{"\\u2028":"  ","number":1.2300e+02}} `, `"` + strings.Repeat("<", MaxValue-2) + `"`}
	for _, value := range values {
		var compact bytes.Buffer
		if err := json.Compact(&compact, []byte(value)); err != nil {
			t.Fatal(err)
		}
		calls := 0
		_, err := callWith(func(request, response []byte) (int32, error) {
			calls++
			want := `{"op":"storage.batch","payload":{"value":` + compact.String() + `}}`
			if string(request) != want {
				t.Fatalf("value spelling changed: input=%d request=%d want=%d", len(value), len(request), len(want))
			}
			return int32(copy(response, `{"ok":true,"value":{},"error":null}`)), nil
		}, "storage.batch", struct {
			Value json.RawMessage `json:"value"`
		}{json.RawMessage(value)})
		if err != nil || calls != 1 {
			t.Fatal(err, calls)
		}
	}
}

func TestRequestExactBoundaryWithoutEncoderNewline(t *testing.T) {
	const envelope = `{"op":"x","payload":""}`
	for _, extra := range []int{0, 1} {
		payload := json.RawMessage(`"` + strings.Repeat("<", MaxRequest-len(envelope)+extra) + `"`)
		calls := 0
		_, err := callWith(func(request, response []byte) (int32, error) {
			calls++
			if len(request) != MaxRequest || request[len(request)-1] == '\n' {
				t.Fatal(len(request))
			}
			return int32(copy(response, `{"ok":true,"value":{},"error":null}`)), nil
		}, "x", payload)
		if extra == 0 && (err != nil || calls != 1) {
			t.Fatal(err, calls)
		}
		if extra == 1 && (err == nil || calls != 0) {
			t.Fatal(err, calls)
		}
	}
}
