package storage

import (
	"encoding/json"
	"errors"
	loader "loader.land/sdk"
	"strings"
	"testing"
)

func TestNativeUnavailable(t *testing.T) {
	_, e := Get("a", "b")
	if !errors.Is(e, loader.ErrHostUnavailable) {
		t.Fatal(e)
	}
}
func TestBatchEncodingAndCount(t *testing.T) {
	m := Mutation{Kind: Put, Collection: "a", Key: "b", Value: json.RawMessage(`null`)}
	invoke := func(op string, p any) (json.RawMessage, error) {
		b, _ := json.Marshal(p)
		if op != "storage.batch" || !strings.Contains(string(b), `"expected_version":0`) || !strings.Contains(string(b), `"value":null`) {
			t.Fatal(op, string(b))
		}
		return []byte(`{"results":[{"collection":"a","key":"b","version":1}]}`), nil
	}
	if _, e := batch(invoke, m); e != nil {
		t.Fatal(e)
	}
	for _, reply := range []string{`{"results":[]}`, `{"results":null}`, `{"results":[{"collection":"a","key":"b","version":0}]}`, `{"results":[{"collection":"wrong","key":"b","version":1}]}`, `{"results":[{"collection":"a","key":"b","version":1,"extra":0}]}`} {
		_, e := batch(func(string, any) (json.RawMessage, error) { return []byte(reply), nil }, m)
		if !errors.Is(e, loader.ErrInvalidABI) {
			t.Fatal(reply, e)
		}
	}
	_, e := batch(func(op string, p any) (json.RawMessage, error) {
		b, _ := json.Marshal(p)
		if strings.Contains(string(b), `"value"`) {
			t.Fatal(string(b))
		}
		return []byte(`{"results":[{"collection":"a","key":"b","version":2}]}`), nil
	}, Mutation{Kind: Delete, Collection: "a", Key: "b", ExpectedVersion: 1})
	if e != nil {
		t.Fatal(e)
	}
}
func TestLocalInvalid(t *testing.T) {
	fail := func(string, any) (json.RawMessage, error) { t.Fatal("host called"); return nil, nil }
	m := Mutation{Kind: Put, Collection: "a", Key: "b", Value: json.RawMessage(`{}`)}
	for _, ms := range [][]Mutation{nil, {m, m}, {{Kind: Put, Collection: "a", Key: "b", Value: json.RawMessage(`{"a":1,"\u0061":2}`)}}, {{Kind: Delete, Collection: "a", Key: "b", Value: json.RawMessage(`null`)}}, {{Kind: Put, Collection: "a", Key: "b", Value: json.RawMessage(`"` + strings.Repeat("x", 16384) + `"`)}}, {{Kind: Put, Collection: "a", Key: "b", ExpectedVersion: -1, Value: json.RawMessage(`{}`)}}} {
		_, e := batch(fail, ms...)
		var he *loader.HostError
		if !errors.As(e, &he) || he.Code != "invalid_request" {
			t.Fatal(e)
		}
	}
	for _, limit := range []int{-1, 101} {
		_, e := list(fail, "a", ListOptions{Limit: limit})
		var he *loader.HostError
		if !errors.As(e, &he) || he.Code != "invalid_request" {
			t.Fatal(e)
		}
	}
	for _, name := range []string{"", "\x00", string([]byte{255}), strings.Repeat("x", 129)} {
		if _, e := get(fail, name, "k"); e == nil {
			t.Fatal(name)
		}
	}
}
func TestListDefaultsAndInvariants(t *testing.T) {
	for _, limit := range []int{0, 1, 100} {
		_, e := list(func(op string, p any) (json.RawMessage, error) {
			b, _ := json.Marshal(p)
			want := limit
			if want == 0 {
				want = 20
			}
			var x struct{ Limit int }
			json.Unmarshal(b, &x)
			if x.Limit != want {
				t.Fatal(string(b))
			}
			return []byte(`{"records":[],"next_cursor":""}`), nil
		}, "a", ListOptions{Limit: limit})
		if e != nil {
			t.Fatal(e)
		}
	}
	for _, reply := range []string{`{"records":null,"next_cursor":""}`, `{"records":[],"next_cursor":null}`, `{"records":[{"key":"b","value":{},"version":0}],"next_cursor":""}`, `{"records":[{"key":"b","value":{"x":1,"x":2},"version":1}],"next_cursor":""}`, `{"records":[{"key":"b","value":{},"version":1},{"key":"a","value":{},"version":2}],"next_cursor":""}`} {
		_, e := list(func(string, any) (json.RawMessage, error) { return []byte(reply), nil }, "a", ListOptions{})
		if !errors.Is(e, loader.ErrInvalidABI) {
			t.Fatal(reply, e)
		}
	}
}
func TestGetStrict(t *testing.T) {
	for _, reply := range []string{`{"key":"other","value":null,"version":1}`, `{"key":"b","version":1}`, `{"key":"b","value":null,"version":null}`, `{"key":"b","value":null,"version":1.2}`, `{"key":"b","value":null,"version":1,"extra":0}`} {
		_, e := get(func(string, any) (json.RawMessage, error) { return []byte(reply), nil }, "a", "b")
		if !errors.Is(e, loader.ErrInvalidABI) {
			t.Fatal(reply, e)
		}
	}
}

func TestBatchPreNormalizationBound(t *testing.T) {
	fail := func(string, any) (json.RawMessage, error) { t.Fatal("oversize request reached host"); return nil, nil }
	var mutations []Mutation
	for i := 0; i < 5; i++ {
		mutations = append(mutations, Mutation{Kind: Put, Collection: "a", Key: string(rune('a' + i)), Value: json.RawMessage(strings.Repeat(" ", 14000) + `null`)})
	}
	_, err := batch(fail, mutations...)
	var he *loader.HostError
	if !errors.As(err, &he) || he.Code != "invalid_request" {
		t.Fatal(err)
	}
}
func TestRecordAndPageBounds(t *testing.T) {
	big := `{"key":"b","value":"` + strings.Repeat("x", 16384) + `","version":1}`
	_, err := get(func(string, any) (json.RawMessage, error) { return []byte(big), nil }, "a", "b")
	if !errors.Is(err, loader.ErrInvalidABI) {
		t.Fatal(err)
	}
	records := make([]Record, 101)
	for i := range records {
		records[i] = Record{Key: string(rune(256 + i)), Value: json.RawMessage(`null`), Version: 1}
	}
	b, _ := json.Marshal(Page{Records: records})
	_, err = list(func(string, any) (json.RawMessage, error) { return b, nil }, "a", ListOptions{Limit: 100})
	if !errors.Is(err, loader.ErrInvalidABI) {
		t.Fatal(err)
	}
	for _, cursor := range []string{"=", "AA\n", strings.Repeat("A", 4097)} {
		if validCursor(cursor) {
			t.Fatal(cursor)
		}
	}
}
