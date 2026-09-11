// Command host is the public SDK compatibility fixture. It is never shipped as
// an application example: platform staging supplies trusted authority and SQL.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	loader "loader.land/sdk"
	"loader.land/sdk/identity"
	"loader.land/sdk/storage"
	"net/http"
	"os"
	"strings"
)

func main() {
	loader.Serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if e := exercise(r.URL.Query().Get("mode")); e != nil {
			fmt.Fprintln(os.Stderr, e)
			http.Error(w, e.Error(), 500)
			return
		}
		loader.JSON(w, http.StatusOK, map[string]string{"sdk": "ok"})
	}))
}
func exercise(mode string) error {
	p, e := identity.Current()
	if mode == "denied" {
		if !errors.Is(e, loader.ErrCapabilityDenied) {
			return fmt.Errorf("capability: %v", e)
		}
		return nil
	}
	if e != nil || p.Authenticated || p.ID != "" || p.IsOwner {
		return fmt.Errorf("anonymous: %+v %v", p, e)
	}
	if mode == "write-json" {
		return exerciseWriteJSON()
	}
	if mode == "escaped" {
		r, e := storage.Get("sdk", "escaped")
		if e != nil {
			return e
		}
		var value string
		if json.Unmarshal(r.Value, &value) != nil || value != strings.Repeat("<", 3000) || len(r.Value) != 18002 {
			return fmt.Errorf("escaped Get value: bytes=%d", len(r.Value))
		}
		page, e := storage.List("sdk", storage.ListOptions{})
		if e != nil {
			return e
		}
		if len(page.Records) != 1 || string(page.Records[0].Value) != string(r.Value) {
			return fmt.Errorf("escaped List differs")
		}
		return nil
	}
	if mode == "limit" {
		for i := 1; i < 16; i++ {
			if _, e = identity.Current(); e != nil {
				return e
			}
		}
		_, e = identity.Current()
		if !errors.Is(e, loader.ErrHostCallLimit) {
			return fmt.Errorf("limit: %v", e)
		}
		return nil
	}
	if mode == "read" {
		r, e := storage.Get("sdk", "a")
		if e != nil || r.Version != 4 || string(r.Value) != `{"n":2}` {
			return fmt.Errorf("durable read: %+v %v", r, e)
		}
		return nil
	}
	if mode == "safe" {
		_, e = storage.Batch(storage.Mutation{Kind: storage.Put, Collection: "sdk", Key: "safe", Value: json.RawMessage(`true`)})
		if !errors.Is(e, loader.ErrCapabilityDenied) {
			return fmt.Errorf("safe method: %v", e)
		}
		return nil
	}
	b, e := storage.Batch(storage.Mutation{Kind: storage.Put, Collection: "sdk", Key: "a", Value: json.RawMessage(`{"n":1}`)}, storage.Mutation{Kind: storage.Put, Collection: "sdk", Key: "b", Value: json.RawMessage(`null`)})
	if e != nil || len(b.Results) != 2 || b.Results[0].Version != 1 || b.Results[1].Version != 2 {
		return fmt.Errorf("create: %+v %v", b, e)
	}
	r, e := storage.Get("sdk", "a")
	if e != nil || r.Version != 1 || string(r.Value) != `{"n":1}` {
		return fmt.Errorf("get: %+v %v", r, e)
	}
	page, e := storage.List("sdk", storage.ListOptions{Limit: 1})
	if e != nil || len(page.Records) != 1 || page.Records[0].Key != "a" || page.NextCursor == "" {
		return fmt.Errorf("page1: %+v %v", page, e)
	}
	page, e = storage.List("sdk", storage.ListOptions{Cursor: page.NextCursor})
	if e != nil || len(page.Records) != 1 || page.Records[0].Key != "b" || page.NextCursor != "" {
		return fmt.Errorf("page2: %+v %v", page, e)
	}
	_, e = storage.Batch(storage.Mutation{Kind: storage.Put, Collection: "sdk", Key: "a", Value: json.RawMessage(`false`), ExpectedVersion: 0})
	if !errors.Is(e, loader.ErrConflict) {
		return fmt.Errorf("conflict: %v", e)
	}
	b, e = storage.Batch(storage.Mutation{Kind: storage.Delete, Collection: "sdk", Key: "a", ExpectedVersion: 1})
	if e != nil || b.Results[0].Version != 3 {
		return fmt.Errorf("delete: %+v %v", b, e)
	}
	_, e = storage.Get("sdk", "a")
	if !errors.Is(e, loader.ErrNotFound) {
		return fmt.Errorf("missing: %v", e)
	}
	b, e = storage.Batch(storage.Mutation{Kind: storage.Put, Collection: "sdk", Key: "a", Value: json.RawMessage(`{"n":2}`)})
	if e != nil || b.Results[0].Version != 4 {
		return fmt.Errorf("recreate: %+v %v", b, e)
	}
	return nil
}

// The enclosing exercise has already consumed exactly one Current call.
func exerciseWriteJSON() error {
	values := []json.RawMessage{
		json.RawMessage(`"` + strings.Repeat("<>&", 1000) + `"`),
		json.RawMessage(`{"<\u003e&  ":{"\\u2028":"  ","number":1.2300e+02}}`),
		json.RawMessage(`"` + strings.Repeat("<", 16382) + `"`),
	}
	keys := []string{"html", "nested", "maximum"}
	mutations := make([]storage.Mutation, len(values))
	for i, value := range values {
		mutations[i] = storage.Mutation{Kind: storage.Put, Collection: "write", Key: keys[i], Value: value}
	}
	result, err := storage.Batch(mutations...)
	if err != nil || len(result.Results) != 3 {
		return fmt.Errorf("write JSON batch: %v", err)
	}
	for i, key := range keys {
		rec, err := storage.Get("write", key)
		wire, _ := json.Marshal(values[i])
		if err != nil || string(rec.Value) != string(wire) || rec.Version != result.Results[i].Version {
			return fmt.Errorf("write JSON read %s: %v", key, err)
		}
	}
	page, err := storage.List("write", storage.ListOptions{})
	if err != nil || len(page.Records) != 3 {
		return fmt.Errorf("write JSON list: %v", err)
	}
	invalid := [][]storage.Mutation{
		{{Kind: storage.Put, Collection: "write", Key: "oversize", Value: json.RawMessage(`"` + strings.Repeat("<", 16383) + `"`)}},
		{{Kind: storage.Put, Collection: "write", Key: "duplicate", Value: json.RawMessage(`{"a":1,"\u0061":2}`)}},
		{{Kind: storage.Put, Collection: "write", Key: "utf8", Value: json.RawMessage{'"', 255, '"'}}},
	}
	var full, original []storage.Mutation
	for i := 0; i < 5; i++ {
		full = append(full, storage.Mutation{Kind: storage.Put, Collection: "write", Key: fmt.Sprintf("full%d", i), Value: values[2]})
		original = append(original, storage.Mutation{Kind: storage.Put, Collection: "write", Key: fmt.Sprintf("space%d", i), Value: json.RawMessage(strings.Repeat(" ", 14000) + `null`)})
	}
	invalid = append(invalid, full, original)
	for _, ms := range invalid {
		_, err := storage.Batch(ms...)
		var host *loader.HostError
		if !errors.As(err, &host) || host.Code != "invalid_request" {
			return fmt.Errorf("invalid JSON was not rejected: %v", err)
		}
	}
	// Six actual calls above (Current, Batch, three Gets, List). Rejected writes
	// must consume none: fill the remaining ten, then observe the unchanged cap.
	for i := 6; i < 16; i++ {
		if _, err := identity.Current(); err != nil {
			return fmt.Errorf("invalid write consumed a host call: %v", err)
		}
	}
	if _, err := identity.Current(); !errors.Is(err, loader.ErrHostCallLimit) {
		return fmt.Errorf("write call accounting: %v", err)
	}
	return nil
}
