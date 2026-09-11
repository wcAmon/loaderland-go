package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// This verifies the actual public SDK wasm32 call in CI. The independent
// platform staging fixture additionally executes it against real Service/SQL.
func TestSDKHostImport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sdk.wasm")
	build := exec.Command("go", "build", "-trimpath", "-o", path, "./internal/testfixture/host")
	build.Dir = ".."
	build.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0", "GOWORK=off")
	if out, e := build.CombinedOutput(); e != nil {
		t.Fatalf("build: %v %s", e, out)
	}
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(1024))
	defer rt.Close(ctx)
	compiled, e := rt.CompileModule(ctx, b)
	if e != nil {
		t.Fatal(e)
	}
	defer compiled.Close(ctx)
	imports := 0
	for _, f := range compiled.ImportedFunctions() {
		mod, name, _ := f.Import()
		if mod != "loader_v1" {
			continue
		}
		imports++
		if name != "call" || !bytes.Equal(f.ParamTypes(), []api.ValueType{api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32}) || !bytes.Equal(f.ResultTypes(), []api.ValueType{api.ValueTypeI32}) {
			t.Fatalf("wrong import %s.%s %v -> %v", mod, name, f.ParamTypes(), f.ResultTypes())
		}
	}
	if imports != 1 {
		t.Fatal(imports)
	}
	t.Log("loader_v1.call(i32,i32,i32,i32)->i32")
	calls := 0
	escapedMode := false
	writeMode := false
	writeCalls := 0
	written := map[string]map[string]any{}
	_, e = rt.NewHostModuleBuilder("loader_v1").NewFunctionBuilder().WithFunc(func(ctx context.Context, m api.Module, rp, rl, sp, sc uint32) int32 {
		calls++
		if rl == 0 || rl > 65536 || sc != 1048576 {
			t.Fatal(rl, sc)
		}
		request, ok := m.Memory().Read(rp, rl)
		if !ok {
			t.Fatalf("request: %q", request)
		}
		reply := []byte(`{"ok":false,"value":null,"error":{"code":"capability_denied","message":"Denied"}}`)
		if writeMode {
			writeCalls++
			var envelope struct {
				Op      string          `json:"op"`
				Payload json.RawMessage `json:"payload"`
			}
			if json.Unmarshal(request, &envelope) != nil {
				t.Fatal("invalid emitted request")
			}
			var value any
			if writeCalls > 16 {
				reply = []byte(`{"ok":false,"value":null,"error":{"code":"call_limit","message":"Host call limit exceeded"}}`)
			} else {
				switch envelope.Op {
				case "identity.current":
					value = map[string]any{"authenticated": false, "id": "", "is_owner": false}
				case "storage.batch":
					var payload struct {
						Mutations []struct {
							Collection, Key string
							Value           json.RawMessage
							ExpectedVersion int64 `json:"expected_version"`
						}
					}
					if json.Unmarshal(envelope.Payload, &payload) != nil || len(payload.Mutations) != 3 || len(written) != 0 {
						t.Fatal("unexpected public Batch calls")
					}
					expected := []string{`"` + strings.Repeat("<>&", 1000) + `"`, `{"<\u003e&  ":{"\\u2028":"  ","number":1.2300e+02}}`, `"` + strings.Repeat("<", 16382) + `"`}
					results := []any{}
					for i, m := range payload.Mutations {
						if string(m.Value) != expected[i] || m.ExpectedVersion != 0 || m.Collection != "write" {
							t.Fatalf("emitted value bytes=%d want=%d", len(m.Value), len(expected[i]))
						}
						written[m.Key] = map[string]any{"key": m.Key, "value": m.Value, "version": i + 1}
						results = append(results, map[string]any{"collection": m.Collection, "key": m.Key, "version": i + 1})
					}
					value = map[string]any{"results": results}
				case "storage.get":
					var payload struct{ Collection, Key string }
					if json.Unmarshal(envelope.Payload, &payload) != nil || payload.Collection != "write" || written[payload.Key] == nil {
						t.Fatal("unexpected Get")
					}
					value = written[payload.Key]
				case "storage.list":
					value = map[string]any{"records": []any{written["html"], written["maximum"], written["nested"]}, "next_cursor": ""}
				default:
					t.Fatal("unexpected write import operation", envelope.Op)
				}
				reply, e = json.Marshal(map[string]any{"ok": true, "value": value, "error": nil})
				if e != nil {
					t.Fatal(e)
				}
			}
		} else if escapedMode {
			var value any
			record := map[string]any{"key": "escaped", "value": json.RawMessage(`"` + strings.Repeat("<", 3000) + `"`), "version": 1}
			switch string(request) {
			case `{"op":"identity.current","payload":{}}`:
				value = map[string]any{"authenticated": false, "id": "", "is_owner": false}
			case `{"op":"storage.get","payload":{"collection":"sdk","key":"escaped"}}`:
				value = record
			case `{"op":"storage.list","payload":{"collection":"sdk","prefix":"","cursor":"","limit":20}}`:
				value = map[string]any{"records": []any{record}, "next_cursor": ""}
			default:
				t.Fatalf("unexpected request: %q", request)
			}
			reply, e = json.Marshal(map[string]any{"ok": true, "value": value, "error": nil})
			if e != nil {
				t.Fatal(e)
			}
		} else if string(request) != `{"op":"identity.current","payload":{}}` {
			t.Fatalf("unexpected request: %q", request)
		}
		if !m.Memory().Write(sp, reply) {
			t.Fatal("invalid output range")
		}
		return int32(len(reply))
	}).Export("call").Instantiate(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = wasi_snapshot_preview1.Instantiate(ctx, rt); e != nil {
		t.Fatal(e)
	}
	response := runCGI(t, ctx, rt, compiled, "GET", "mode=denied", "", "")
	if response.status != 200 || calls != 1 {
		t.Fatal(response, calls)
	}
	escapedMode = true
	response = runCGI(t, ctx, rt, compiled, "GET", "mode=escaped", "", "")
	if response.status != 200 || calls != 4 {
		t.Fatal(response, calls)
	}
	t.Log("host-escaped 3002-byte stored value (18002 wire bytes) passed public Get and List")
	writeMode = true
	response = runCGI(t, ctx, rt, compiled, "POST", "mode=write-json", "", "")
	if response.status != 200 || writeCalls != 17 || calls != 21 || len(written) != 3 {
		t.Fatal(response, writeCalls, calls, len(written))
	}
	t.Log("public Batch preserves HTML/nested names/line separators/number spellings/exact16KiB; invalid writes consume no imported calls; exact17th call rejected")

}
