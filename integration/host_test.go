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
		if escapedMode {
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

}
