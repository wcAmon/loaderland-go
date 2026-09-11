// Package storage provides app-scoped versioned JSON records. The host enforces
// release capabilities, current grants, visitor authority and execution limits.
package storage

import (
	"encoding/base64"
	"encoding/json"
	loader "loader.land/sdk"
	"loader.land/sdk/internal/hostcall"
	"strings"
)

type Record struct {
	Key     string          `json:"key"`
	Value   json.RawMessage `json:"value"`
	Version int64           `json:"version"`
}

// ListOptions selects a best-effort keyset page, not a snapshot across writes.
// Limit zero defaults to 20; otherwise it must be between 1 and 100.
type ListOptions struct {
	Prefix, Cursor string
	Limit          int
}
type Page struct {
	Records    []Record `json:"records"`
	NextCursor string   `json:"next_cursor"`
}
type MutationKind string

const (
	Put    MutationKind = "put"
	Delete MutationKind = "delete"
)

type Mutation struct {
	Kind            MutationKind    `json:"kind"`
	Collection      string          `json:"collection"`
	Key             string          `json:"key"`
	Value           json.RawMessage `json:"value,omitempty"`
	ExpectedVersion int64           `json:"expected_version"`
}
type MutationResult struct {
	Collection string `json:"collection"`
	Key        string `json:"key"`
	Version    int64  `json:"version"`
}
type BatchResult struct {
	Results []MutationResult `json:"results"`
}

// Get returns ErrNotFound for an absent key.
func Get(collection, key string) (Record, error) { return get(hostcall.Call, collection, key) }

// List returns records ordered by UTF8 bytes. Treat NextCursor as opaque.
func List(collection string, options ListOptions) (Page, error) {
	return list(hostcall.Call, collection, options)
}

// Batch atomically applies 1..16 distinct-key mutations in input order. Version
// zero means absent; Delete requires a present matching version. No retry occurs.
func Batch(mutations ...Mutation) (BatchResult, error) { return batch(hostcall.Call, mutations...) }
func get(call hostcall.Caller, collection, key string) (Record, error) {
	if !hostcall.ValidName(collection, false) || !hostcall.ValidName(key, false) {
		return Record{}, hostcall.InvalidRequest()
	}
	b, e := call("storage.get", struct {
		Collection string `json:"collection"`
		Key        string `json:"key"`
	}{collection, key})
	if e != nil {
		return Record{}, e
	}
	r, e := record(b)
	if e != nil || r.Key != key {
		return Record{}, loader.ErrInvalidABI
	}
	return r, nil
}
func record(b []byte) (Record, error) {
	o, e := hostcall.Object(b, "key", "value", "version")
	if e != nil {
		return Record{}, e
	}
	var r Record
	if hostcall.Decode(o["key"], &r.Key) != nil || !hostcall.ValidName(r.Key, false) || hostcall.Decode(o["version"], &r.Version) != nil || r.Version <= 0 || !validRecordValueSize(o["value"]) {
		return Record{}, loader.ErrInvalidABI
	}
	r.Value = o["value"]
	return r, nil
}

// validRecordValueSize requires a validated JSON value. Go's host encoder
// expands literal <, >, &, U+2028 and U+2029 inside strings (including keys).
// Already escaped spellings have the same wire form, so the original stored
// lexical size is unknowable. Bound the smallest possible original instead;
// the host remains authoritative for the exact stored-byte quota. Preserve the
// returned wire bytes, all other escapes and number spellings unchanged.
func validRecordValueSize(value []byte) bool {
	if len(value) > 6*hostcall.MaxValue {
		return false
	}
	possibleSize := len(value)
	inString := false
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '"':
			inString = !inString
		case '\\':
			if !inString {
				continue
			}
			if i+6 <= len(value) {
				switch string(value[i : i+6]) {
				case `\u003c`, `\u003e`, `\u0026`:
					possibleSize -= 5
				case `\u2028`, `\u2029`:
					possibleSize -= 3
				}
			}
			// Skip the escaped byte even for a non-discounted escape. In particular,
			// a literal backslash followed by u003c must never receive a discount.
			i++
		}
	}
	return possibleSize <= hostcall.MaxValue
}

func validCursor(s string) bool {
	if len(s) > 4096 {
		return false
	}
	if s == "" {
		return true
	}
	raw, e := base64.RawURLEncoding.Strict().DecodeString(s)
	return e == nil && base64.RawURLEncoding.EncodeToString(raw) == s
}
func list(call hostcall.Caller, collection string, options ListOptions) (Page, error) {
	if options.Limit == 0 {
		options.Limit = 20
	}
	if !hostcall.ValidName(collection, false) || !hostcall.ValidName(options.Prefix, true) || !validCursor(options.Cursor) || options.Limit < 1 || options.Limit > 100 {
		return Page{}, hostcall.InvalidRequest()
	}
	b, e := call("storage.list", struct {
		Collection string `json:"collection"`
		Prefix     string `json:"prefix"`
		Cursor     string `json:"cursor"`
		Limit      int    `json:"limit"`
	}{collection, options.Prefix, options.Cursor, options.Limit})
	if e != nil {
		return Page{}, e
	}
	o, e := hostcall.Object(b, "records", "next_cursor")
	if e != nil {
		return Page{}, e
	}
	var raw []json.RawMessage
	var p Page
	if hostcall.Decode(o["records"], &raw) != nil || len(raw) > options.Limit || hostcall.Decode(o["next_cursor"], &p.NextCursor) != nil || !validCursor(p.NextCursor) || (len(raw) == 0 && p.NextCursor != "") {
		return Page{}, loader.ErrInvalidABI
	}
	p.Records = make([]Record, 0, len(raw))
	for _, b := range raw {
		r, e := record(b)
		if e != nil || !strings.HasPrefix(r.Key, options.Prefix) || (len(p.Records) > 0 && r.Key <= p.Records[len(p.Records)-1].Key) {
			return Page{}, loader.ErrInvalidABI
		}
		p.Records = append(p.Records, r)
	}
	return p, nil
}
func batch(call hostcall.Caller, mutations ...Mutation) (BatchResult, error) {
	if len(mutations) < 1 || len(mutations) > 16 {
		return BatchResult{}, hostcall.InvalidRequest()
	}
	seen := map[[2]string]bool{}
	rawSize := 0
	for _, m := range mutations {
		target := [2]string{m.Collection, m.Key}
		if !hostcall.ValidName(m.Collection, false) || !hostcall.ValidName(m.Key, false) || m.ExpectedVersion < 0 || seen[target] {
			return BatchResult{}, hostcall.InvalidRequest()
		}
		seen[target] = true
		switch m.Kind {
		case Put:
			if len(m.Value) > hostcall.MaxValue || !hostcall.ValidJSON(m.Value) {
				return BatchResult{}, hostcall.InvalidRequest()
			}
		case Delete:
			if len(m.Value) != 0 {
				return BatchResult{}, hostcall.InvalidRequest()
			}
		default:
			return BatchResult{}, hostcall.InvalidRequest()
		}
		// Encoding compacts RawMessage. Account the original bytes first so
		// whitespace cannot circumvent the full pre-normalization request bound.
		encoded, e := hostcall.EncodeRequest(m)
		if e != nil {
			return BatchResult{}, hostcall.InvalidRequest()
		}
		var compact []byte
		if m.Kind == Put {
			compact, _ = hostcall.EncodeRequest(m.Value)
		}
		rawSize += len(encoded) + len(m.Value) - len(compact)
	}
	// Exact envelope bytes plus commas between encoded mutation objects.
	if rawSize+len(`{"op":"storage.batch","payload":{"mutations":[]}}`)+len(mutations)-1 > hostcall.MaxRequest {
		return BatchResult{}, hostcall.InvalidRequest()
	}
	b, e := call("storage.batch", struct {
		Mutations []Mutation `json:"mutations"`
	}{mutations})
	if e != nil {
		return BatchResult{}, e
	}
	o, e := hostcall.Object(b, "results")
	if e != nil {
		return BatchResult{}, e
	}
	var raw []json.RawMessage
	if hostcall.Decode(o["results"], &raw) != nil || len(raw) != len(mutations) {
		return BatchResult{}, loader.ErrInvalidABI
	}
	out := BatchResult{Results: make([]MutationResult, 0, len(raw))}
	for i, b := range raw {
		o, e := hostcall.Object(b, "collection", "key", "version")
		if e != nil {
			return BatchResult{}, e
		}
		var r MutationResult
		if hostcall.Decode(o["collection"], &r.Collection) != nil || hostcall.Decode(o["key"], &r.Key) != nil || hostcall.Decode(o["version"], &r.Version) != nil || r.Collection != mutations[i].Collection || r.Key != mutations[i].Key || r.Version <= 0 || r.Version <= mutations[i].ExpectedVersion || (i > 0 && r.Version != out.Results[i-1].Version+1) {
			return BatchResult{}, loader.ErrInvalidABI
		}
		out.Results = append(out.Results, r)
	}
	return out, nil
}
