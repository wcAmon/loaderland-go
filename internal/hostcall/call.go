// Package hostcall implements the private, synchronous loader_v1 protocol.
package hostcall

import (
	"bytes"
	"encoding/json"
	"io"
	loader "loader.land/sdk"
	"unicode/utf8"
)

const MaxRequest = 64 << 10
const MaxResponse = 1 << 20
const MaxValue = 16 << 10

type Caller func(string, any) (json.RawMessage, error)

func InvalidRequest() error {
	return &loader.HostError{Code: "invalid_request", Message: "Invalid SDK request"}
}
func Call(op string, payload any) (json.RawMessage, error) { return callWith(invoke, op, payload) }
func callWith(invoke func([]byte, []byte) (int32, error), op string, payload any) (json.RawMessage, error) {
	request, err := EncodeRequest(struct {
		Op      string `json:"op"`
		Payload any    `json:"payload"`
	}{op, payload})
	if err != nil || len(request) > MaxRequest || !ValidJSON(request) {
		return nil, InvalidRequest()
	}
	response := make([]byte, MaxResponse)
	n, err := invoke(request, response)
	if err != nil {
		return nil, err
	}
	if n <= 0 || n > MaxResponse {
		return nil, loader.ErrInvalidABI
	}
	b := bytes.Clone(response[:n])
	o, err := Object(b, "ok", "value", "error")
	if err != nil {
		return nil, err
	}
	var ok bool
	if Decode(o["ok"], &ok) != nil {
		return nil, loader.ErrInvalidABI
	}
	if ok {
		if !bytes.Equal(o["error"], []byte("null")) || bytes.Equal(o["value"], []byte("null")) {
			return nil, loader.ErrInvalidABI
		}
		return o["value"], nil
	}
	if !bytes.Equal(o["value"], []byte("null")) {
		return nil, loader.ErrInvalidABI
	}
	e, err := Object(o["error"], "code", "message")
	if err != nil {
		return nil, err
	}
	var he loader.HostError
	if Decode(e["code"], &he.Code) != nil || he.Code == "" || Decode(e["message"], &he.Message) != nil {
		return nil, loader.ErrInvalidABI
	}
	return nil, &he
}

// ValidJSON checks duplicate decoded names with a token stream, retaining only
// names of open objects. Numbers are never converted to float64 or a value tree.
func ValidJSON(b []byte) bool {
	if !utf8.Valid(b) || !json.Valid(b) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	type frame struct {
		object bool
		key    bool
		seen   map[string]struct{}
	}
	stack := []frame{}
	for {
		tok, e := d.Token()
		if e == io.EOF {
			return true
		}
		if e != nil {
			return false
		}
		if delim, ok := tok.(json.Delim); ok {
			if delim == '}' || delim == ']' {
				stack = stack[:len(stack)-1]
				continue
			}
			if len(stack) > 0 && stack[len(stack)-1].object {
				stack[len(stack)-1].key = true
			}
			f := frame{object: delim == '{', key: delim == '{'}
			if f.object {
				f.seen = map[string]struct{}{}
			}
			stack = append(stack, f)
			continue
		}
		if len(stack) > 0 && stack[len(stack)-1].object {
			f := &stack[len(stack)-1]
			if f.key {
				s, ok := tok.(string)
				if !ok {
					return false
				}
				if _, exists := f.seen[s]; exists {
					return false
				}
				f.seen[s] = struct{}{}
			}
			f.key = !f.key
		}
	}
}

// Object requires exactly the listed, case-sensitive members. Nulls are checked
// separately because arbitrary record JSON is allowed to contain null.
func Object(b []byte, fields ...string) (map[string]json.RawMessage, error) {
	if len(b) == 0 || len(b) > MaxResponse || !ValidJSON(b) {
		return nil, loader.ErrInvalidABI
	}
	var o map[string]json.RawMessage
	if json.Unmarshal(b, &o) != nil || o == nil || len(o) != len(fields) {
		return nil, loader.ErrInvalidABI
	}
	for _, f := range fields {
		if _, ok := o[f]; !ok {
			return nil, loader.ErrInvalidABI
		}
	}
	return o, nil
}
func Decode(b []byte, dst any) error {
	if len(b) == 0 || bytes.Equal(bytes.TrimSpace(b), []byte("null")) || json.Unmarshal(b, dst) != nil {
		return loader.ErrInvalidABI
	}
	return nil
}
func ValidName(s string, empty bool) bool {
	if (!empty && s == "") || len(s) > 128 || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}
