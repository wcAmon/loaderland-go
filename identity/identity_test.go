package identity

import (
	"encoding/json"
	"errors"
	loader "loader.land/sdk"
	"testing"
)

func TestNativeUnavailable(t *testing.T) {
	_, e := Current()
	if !errors.Is(e, loader.ErrHostUnavailable) {
		t.Fatal(e)
	}
}
func TestPrincipalStrict(t *testing.T) {
	for _, v := range []string{`{}`, `{"authenticated":false,"id":"x","is_owner":false}`, `{"authenticated":false,"id":"","is_owner":true}`, `{"authenticated":true,"id":"","is_owner":false}`, `{"authenticated":true,"id":null,"is_owner":false}`, `{"authenticated":false,"id":"","is_owner":false,"role":"owner"}`, `{"Authenticated":false,"id":"","is_owner":false}`} {
		_, e := current(func(op string, p any) (json.RawMessage, error) { return []byte(v), nil })
		if !errors.Is(e, loader.ErrInvalidABI) {
			t.Fatal(v, e)
		}
	}
	for _, v := range []string{`{"authenticated":false,"id":"","is_owner":false}`, `{"authenticated":true,"id":"opaque","is_owner":true}`} {
		_, e := current(func(op string, p any) (json.RawMessage, error) {
			if op != "identity.current" {
				t.Fatal(op)
			}
			b, _ := json.Marshal(p)
			if string(b) != "{}" {
				t.Fatal(string(b))
			}
			return []byte(v), nil
		})
		if e != nil {
			t.Fatal(e)
		}
	}
}
