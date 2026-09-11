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

// json.Marshal(Record/Page) matches the unchanged host's RawMessage encoding.
// The stored JSON limit applies before Marshal's HTML/line-separator escaping.
func TestHostEncodedRecordValueBounds(t *testing.T) {
	tests := []struct {
		name   string
		stored json.RawMessage
		valid  bool
	}{
		{"review less-than", json.RawMessage(`"` + strings.Repeat("<", 3000) + `"`), true},
		{"maximum less-than", json.RawMessage(`"` + strings.Repeat("<", 16382) + `"`), true},
		{"maximum greater-than", json.RawMessage(`"` + strings.Repeat(">", 16382) + `"`), true},
		{"maximum ampersand", json.RawMessage(`"` + strings.Repeat("&", 16382) + `"`), true},
		{"maximum line separator", json.RawMessage(`"` + strings.Repeat("\u2028", 5460) + `xx"`), true},
		{"maximum paragraph separator", json.RawMessage(`"` + strings.Repeat("\u2029", 5460) + `xx"`), true},
		{"nested arbitrary fields", json.RawMessage(`{"<":["&",{"nested":"\u2028\u2029>"}],"number":1e999,"literal":"\\u003c"}`), true},
		{"maximum plain", json.RawMessage(`"` + strings.Repeat("x", 16382) + `"`), true},
		{"overlimit plain", json.RawMessage(`"` + strings.Repeat("x", 16383) + `"`), false},
		{"overlimit less-than", json.RawMessage(`"` + strings.Repeat("<", 16383) + `"`), false},
		{"overlimit wire expansion", json.RawMessage(`"` + strings.Repeat("<", 16384) + `"`), false},
		{"overlimit line separator", json.RawMessage(`"` + strings.Repeat("\u2028", 5461) + `"`), false},
		{"escaped backslash is literal", json.RawMessage(`"` + strings.Repeat(`\\u003c`, 2400) + `"`), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recordWire, e := json.Marshal(Record{Key: "b", Value: tt.stored, Version: 1})
			if e != nil {
				t.Fatal(e)
			}
			var encoded struct{ Value json.RawMessage }
			if e = json.Unmarshal(recordWire, &encoded); e != nil {
				t.Fatal(e)
			}
			t.Logf("stored bytes=%d host value bytes=%d", len(tt.stored), len(encoded.Value))
			got, e := get(func(string, any) (json.RawMessage, error) { return recordWire, nil }, "a", "b")
			if !tt.valid {
				if !errors.Is(e, loader.ErrInvalidABI) {
					t.Fatalf("Get accepted overlimit value: %v", e)
				}
			} else {
				if e != nil {
					t.Errorf("Get rejected valid stored JSON: %v", e)
				}
				if e == nil && string(got.Value) != string(encoded.Value) {
					t.Fatal("Get changed wire value bytes")
				}
			}
			pageWire, e := json.Marshal(Page{Records: []Record{{Key: "b", Value: tt.stored, Version: 1}}})
			if e != nil {
				t.Fatal(e)
			}
			page, e := list(func(string, any) (json.RawMessage, error) { return pageWire, nil }, "a", ListOptions{})
			if !tt.valid {
				if !errors.Is(e, loader.ErrInvalidABI) {
					t.Fatalf("List accepted overlimit value: %v", e)
				}
			} else {
				if e != nil {
					t.Fatalf("List rejected valid stored JSON: %v", e)
				}
				if len(page.Records) != 1 || string(page.Records[0].Value) != string(encoded.Value) {
					t.Fatal("List changed wire value bytes")
				}
			}
		})
	}
}

func TestRecordEscapingPreimageAmbiguity(t *testing.T) {
	literal := json.RawMessage(`"` + strings.Repeat("<", 3000) + `"`)
	escaped := json.RawMessage(`"` + strings.Repeat(`\u003c`, 3000) + `"`)
	a, _ := json.Marshal(Record{Key: "b", Value: literal, Version: 1})
	b, _ := json.Marshal(Record{Key: "b", Value: escaped, Version: 1})
	if string(a) != string(b) || len(literal) >= len(escaped) {
		t.Fatal("expected lossy host encoding collision")
	}
	r, e := get(func(string, any) (json.RawMessage, error) { return a, nil }, "a", "b")
	if e != nil || string(r.Value) != string(escaped) {
		t.Fatal("possible valid preimage must be accepted without changing bytes", e)
	}
	_, e = batch(func(string, any) (json.RawMessage, error) { t.Fatal("expanded input reached host"); return nil, nil }, Mutation{Kind: Put, Collection: "a", Key: "b", Value: r.Value})
	var he *loader.HostError
	if !errors.As(e, &he) || he.Code != "invalid_request" {
		t.Fatal("Batch input bound changed", e)
	}
	for _, value := range []json.RawMessage{
		json.RawMessage(`"` + strings.Repeat(`\u003C`, 3000) + `"`), // Uppercase form is not introduced by Marshal.
		json.RawMessage(`"` + strings.Repeat(`\u0061`, 3000) + `"`), // Ordinary Unicode escapes are not introduced either.
		json.RawMessage(`{"` + strings.Repeat(`\\u003c`, 2400) + `":null}`),
	} {
		b, _ := json.Marshal(Record{Key: "b", Value: value, Version: 1})
		_, e := get(func(string, any) (json.RawMessage, error) { return b, nil }, "a", "b")
		if !errors.Is(e, loader.ErrInvalidABI) {
			t.Fatal("impossible original accepted", e)
		}
	}
	// Escaped backslashes adjacent to an actual Unicode escape are distinct.
	value := json.RawMessage(`{"` + strings.Repeat("<", 3000) + `":"\\\u003c\"&"}`)
	b, _ = json.Marshal(Record{Key: "b", Value: value, Version: 1})
	if _, e = get(func(string, any) (json.RawMessage, error) { return b, nil }, "a", "b"); e != nil {
		t.Fatal(e)
	}
}

func TestPublicBatchHTMLWriteDomain(t *testing.T) {
	var ms []Mutation
	for i := 0; i < 3; i++ {
		ms = append(ms, Mutation{Kind: Put, Collection: "html", Key: string(rune('a' + i)), Value: json.RawMessage(`"` + strings.Repeat("<", 16382) + `"`)})
	}
	// Native public Batch reaching the immutable native unavailable stub proves
	// both local preflight and the actual serializer accepted the valid request.
	if _, err := Batch(ms...); !errors.Is(err, loader.ErrHostUnavailable) {
		t.Fatal(err)
	}
	ms = append(ms, Mutation{Kind: Put, Collection: "html", Key: "d", Value: ms[0].Value})
	if _, err := Batch(ms...); err == nil || errors.Is(err, loader.ErrHostUnavailable) {
		t.Fatal("full request was not rejected locally", err)
	}
}

func TestPublicBatchExactOriginalRequestBoundary(t *testing.T) {
	const envelope = `{"op":"storage.batch","payload":{"mutations":[]}}`
	const mutationWithoutValue = `{"kind":"put","collection":"a","key":"a","value":,"expected_version":0}`
	budget := 65536 - len(envelope) - 4*len(mutationWithoutValue) - 3
	for _, whitespace := range []bool{false, true} {
		ms := make([]Mutation, 4)
		for i := range ms {
			size := 16384
			if i == 3 {
				size = budget - 3*16384
			}
			value := `"` + strings.Repeat("<", size-2) + `"`
			if whitespace {
				value = strings.Repeat(" ", size-4) + `null`
			}
			ms[i] = Mutation{Kind: Put, Collection: "a", Key: string(rune('a' + i)), Value: json.RawMessage(value)}
		}
		if _, err := Batch(ms...); !errors.Is(err, loader.ErrHostUnavailable) {
			t.Fatal("exact original64KiB request refused", whitespace, err)
		}
		ms[3].Value = append(ms[3].Value, ' ')
		if _, err := Batch(ms...); err == nil || errors.Is(err, loader.ErrHostUnavailable) {
			t.Fatal("original64KiB+1 request reached host", whitespace, err)
		}
	}
}
