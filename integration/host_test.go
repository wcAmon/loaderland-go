package integration_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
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
	_, e = rt.NewHostModuleBuilder("loader_v1").NewFunctionBuilder().WithFunc(func(ctx context.Context, m api.Module, rp, rl, sp, sc uint32) int32 {
		calls++
		if rl == 0 || rl > 65536 || sc != 1048576 {
			t.Fatal(rl, sc)
		}
		request, ok := m.Memory().Read(rp, rl)
		if !ok || string(request) != `{"op":"identity.current","payload":{}}` {
			t.Fatalf("request: %q", request)
		}
		reply := []byte(`{"ok":false,"value":null,"error":{"code":"capability_denied","message":"Denied"}}`)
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
}
