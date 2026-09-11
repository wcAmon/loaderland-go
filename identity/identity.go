// Package identity reads the verified app-local visitor identity.
package identity

import (
	loader "loader.land/sdk"
	"loader.land/sdk/internal/hostcall"
)

type Principal struct {
	Authenticated bool   `json:"authenticated"`
	ID            string `json:"id"`
	IsOwner       bool   `json:"is_owner"`
}

// Current requires identity.read, including for anonymous visitors. IDs are
// opaque and app-local; an anonymous principal has an empty ID and is not owner.
func Current() (Principal, error) { return current(hostcall.Call) }
func current(call hostcall.Caller) (Principal, error) {
	b, e := call("identity.current", struct{}{})
	if e != nil {
		return Principal{}, e
	}
	o, e := hostcall.Object(b, "authenticated", "id", "is_owner")
	if e != nil {
		return Principal{}, e
	}
	var p Principal
	if hostcall.Decode(o["authenticated"], &p.Authenticated) != nil || hostcall.Decode(o["id"], &p.ID) != nil || hostcall.Decode(o["is_owner"], &p.IsOwner) != nil || p.Authenticated != (p.ID != "") || (!p.Authenticated && p.IsOwner) {
		return Principal{}, loader.ErrInvalidABI
	}
	return p, nil
}
