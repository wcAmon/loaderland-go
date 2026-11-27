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

func TestFull(t *testing.T) {
	asked := ""
	call := func(answer string) func(string, any) (json.RawMessage, error) {
		return func(op string, p any) (json.RawMessage, error) {
			b, _ := json.Marshal(p)
			asked = op + " " + string(b)
			return []byte(answer), nil
		}
	}
	f, e := full(call(`{"actor_kind":"member","authenticated":true,"id":"p1","is_owner":false,"member_id":"m1","project_id":"pr1","site_id":"s1"}`))
	if e != nil || asked != `identity.current {"full":true}` {
		t.Fatal(asked, e)
	}
	want := Context{Principal: Principal{Authenticated: true, ID: "p1"}, ActorKind: "member", MemberID: "m1", ProjectID: "pr1", SiteID: "s1"}
	if f != want {
		t.Fatalf("%+v", f)
	}
	// Optional fields may be absent; unknown fields are ignored so a later
	// platform field does not break modules built with this SDK.
	for _, v := range []string{`{"authenticated":false,"id":"","is_owner":false}`, `{"authenticated":true,"id":"o","is_owner":true,"project_id":"pr1","future":{"x":1}}`} {
		if _, e := full(call(v)); e != nil {
			t.Fatal(v, e)
		}
	}
	for _, v := range []string{`{}`, `{"authenticated":true,"id":"","is_owner":false}`, `{"authenticated":false,"id":"","is_owner":true}`, `{"authenticated":false,"id":"x","is_owner":false}`, `{"authenticated":true,"id":"o","is_owner":false,"site_id":"s1"}`, `{"authenticated":true,"id":"o","is_owner":false,"project_id":""}`, `{"authenticated":true,"id":"o","is_owner":false,"member_id":7}`, `{"authenticated":true,"id":"o","is_owner":false,"project_id":null}`, `[]`, `{"authenticated":true,"id":"o","id":"o","is_owner":false}`} {
		if _, e := full(call(v)); !errors.Is(e, loader.ErrInvalidABI) {
			t.Fatal(v, e)
		}
	}
}

func TestFullNativeUnavailable(t *testing.T) {
	if _, e := Full(); !errors.Is(e, loader.ErrHostUnavailable) {
		t.Fatal(e)
	}
}
