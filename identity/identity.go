// Package identity reads the verified app-local visitor identity.
package identity

import (
	"encoding/json"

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
	return principal(o)
}

func principal(o map[string]json.RawMessage) (Principal, error) {
	var p Principal
	if hostcall.Decode(o["authenticated"], &p.Authenticated) != nil || hostcall.Decode(o["id"], &p.ID) != nil || hostcall.Decode(o["is_owner"], &p.IsOwner) != nil || p.Authenticated != (p.ID != "") || (!p.Authenticated && p.IsOwner) {
		return Principal{}, loader.ErrInvalidABI
	}
	return p, nil
}

// Context is the Principal plus where the request runs and who sent it.
// ProjectID is the owner's account space, the same for every site of the
// account; key per-site data by SiteID. On a member session ActorKind is
// "member" and MemberID is set. Fields the platform does not send are empty.
type Context struct {
	Principal
	ActorKind string
	MemberID  string
	ProjectID string
	SiteID    string
}

// Full is Current plus the member, project and site IDs. It needs the same
// identity.read capability and a platform that answers {"full":true}. Fields
// this SDK does not know are ignored, so later platform fields do not break it.
func Full() (Context, error) { return full(hostcall.Call) }
func full(call hostcall.Caller) (Context, error) {
	b, e := call("identity.current", struct {
		Full bool `json:"full"`
	}{true})
	if e != nil {
		return Context{}, e
	}
	var o map[string]json.RawMessage
	if len(b) == 0 || len(b) > hostcall.MaxResponse || !hostcall.ValidJSON(b) || json.Unmarshal(b, &o) != nil || o == nil {
		return Context{}, loader.ErrInvalidABI
	}
	for _, k := range []string{"authenticated", "id", "is_owner"} {
		if _, ok := o[k]; !ok {
			return Context{}, loader.ErrInvalidABI
		}
	}
	p, e := principal(o)
	if e != nil {
		return Context{}, e
	}
	c := Context{Principal: p}
	for _, f := range []struct {
		key string
		dst *string
	}{{"actor_kind", &c.ActorKind}, {"member_id", &c.MemberID}, {"project_id", &c.ProjectID}, {"site_id", &c.SiteID}} {
		if raw, ok := o[f.key]; ok && (hostcall.Decode(raw, f.dst) != nil || *f.dst == "") {
			return Context{}, loader.ErrInvalidABI
		}
	}
	if c.SiteID != "" && c.ProjectID == "" {
		return Context{}, loader.ErrInvalidABI
	}
	return c, nil
}
