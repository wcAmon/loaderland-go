package integration_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

func TestHelloWASI(t *testing.T) {
	outputDir := t.TempDir()
	build := exec.Command("../scripts/build-example.sh", outputDir)
	build.Dir = "."
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build example: %v\n%s", err, output)
	}

	wasmPath := filepath.Join(outputDir, "main.wasm")
	wasm, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(wasm) > 10<<20 {
		t.Fatalf("Wasm size = %d bytes, limit = %d", len(wasm), 10<<20)
	}
	for _, name := range []string{"index.html", "loader.json"} {
		if _, err := os.Stat(filepath.Join(outputDir, name)); err != nil {
			t.Fatalf("missing upload part %s: %v", name, err)
		}
	}

	ctx := context.Background()
	runtimeConfig := wazero.NewRuntimeConfig().
		WithMemoryLimitPages(1024).
		WithCloseOnContextDone(true)
	runtime := wazero.NewRuntimeWithConfig(ctx, runtimeConfig)
	t.Cleanup(func() { _ = runtime.Close(ctx) })
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, runtime); err != nil {
		t.Fatal(err)
	}
	compiled, err := runtime.CompileModule(ctx, wasm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = compiled.Close(ctx) })

	tests := []struct {
		name        string
		method      string
		query       string
		contentType string
		body        string
		wantStatus  int
		wantBody    string
	}{
		{"get", http.MethodGet, "name=Ada", "", "", http.StatusOK, `{"message":"Hello, Ada!"}`},
		{"utf8 get", http.MethodGet, "name=%E4%B8%96%E7%95%8C", "", "", http.StatusOK, `{"message":"Hello, 世界!"}`},
		{"post", http.MethodPost, "", "application/json", `{"message":"hello from WASI"}`, http.StatusOK, `{"message":"hello from WASI"}`},
		{"utf8 post", http.MethodPost, "", "application/json; charset=utf-8", `{"message":"再見"}`, http.StatusOK, `{"message":"再見"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response := runCGI(t, ctx, runtime, compiled, tt.method, tt.query, tt.contentType, tt.body)
			if response.status != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", response.status, tt.wantStatus, response.body)
			}
			var got, want any
			if err := json.Unmarshal(response.body, &got); err != nil {
				t.Fatalf("decode response: %v; body = %q", err, response.body)
			}
			if err := json.Unmarshal([]byte(tt.wantBody), &want); err != nil {
				t.Fatal(err)
			}
			gotJSON, _ := json.Marshal(got)
			wantJSON, _ := json.Marshal(want)
			if !bytes.Equal(gotJSON, wantJSON) {
				t.Fatalf("body = %s, want %s", gotJSON, wantJSON)
			}
		})
	}

	t.Run("cancellation", func(t *testing.T) {
		cancelled, cancel := context.WithCancel(context.Background())
		cancel()
		var stdout bytes.Buffer
		config := moduleConfig(http.MethodGet, "", "", "", &stdout)
		if _, err := runtime.InstantiateModule(cancelled, compiled, config); err == nil {
			t.Fatal("instantiation with cancelled context returned nil error")
		}
	})
}

func TestBuildScriptUsesCallerRelativeOutput(t *testing.T) {
	script, err := filepath.Abs("../scripts/build-example.sh")
	if err != nil {
		t.Fatal(err)
	}
	workingDir := t.TempDir()
	outputName := ".loader-build-relative-test"
	wrongOutput := filepath.Join("..", outputName)
	t.Cleanup(func() { _ = os.RemoveAll(wrongOutput) })

	build := exec.Command(script, outputName)
	build.Dir = workingDir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build example: %v\n%s", err, output)
	}
	for _, name := range []string{"main.wasm", "index.html", "loader.json"} {
		if _, err := os.Stat(filepath.Join(workingDir, outputName, name)); err != nil {
			t.Fatalf("missing caller-relative output %s: %v", name, err)
		}
	}
}

type cgiResponse struct {
	status int
	body   []byte
}

func runCGI(t *testing.T, ctx context.Context, runtime wazero.Runtime, compiled wazero.CompiledModule, method, query, contentType, body string) cgiResponse {
	t.Helper()
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var stdout bytes.Buffer
	config := moduleConfig(method, query, contentType, body, &stdout)
	if _, err := runtime.InstantiateModule(requestCtx, compiled, config); err != nil {
		t.Fatalf("run CGI module: %v; stdout = %q", err, stdout.String())
	}
	return parseCGIResponse(t, stdout.Bytes())
}

func moduleConfig(method, query, contentType, body string, stdout *bytes.Buffer) wazero.ModuleConfig {
	config := wazero.NewModuleConfig().
		WithStdin(strings.NewReader(body)).
		WithStdout(stdout).
		WithStderr(&bytes.Buffer{}).
		WithEnv("GATEWAY_INTERFACE", "CGI/1.1").
		WithEnv("SERVER_PROTOCOL", "HTTP/1.1").
		WithEnv("SERVER_SOFTWARE", "loader-integration").
		WithEnv("REQUEST_METHOD", method).
		WithEnv("SCRIPT_NAME", "").
		WithEnv("PATH_INFO", "/api/echo").
		WithEnv("QUERY_STRING", query).
		WithEnv("SERVER_NAME", "loader.land").
		WithEnv("SERVER_PORT", "443").
		WithEnv("REMOTE_ADDR", "127.0.0.1").
		WithEnv("HTTP_X_LOADER_RELEASE", "integration-release")
	if body != "" {
		config = config.WithEnv("CONTENT_LENGTH", strconv.Itoa(len(body)))
	}
	if contentType != "" {
		config = config.WithEnv("CONTENT_TYPE", contentType)
	}
	return config
}

func parseCGIResponse(t *testing.T, output []byte) cgiResponse {
	t.Helper()
	reader := textproto.NewReader(bufio.NewReader(bytes.NewReader(output)))
	headers, err := reader.ReadMIMEHeader()
	if err != nil {
		t.Fatalf("parse CGI headers: %v; output = %q", err, output)
	}
	status := http.StatusOK
	if value := headers.Get("Status"); value != "" {
		code, err := strconv.Atoi(strings.Fields(value)[0])
		if err != nil {
			t.Fatalf("parse CGI status %q: %v", value, err)
		}
		status = code
	}
	body, err := io.ReadAll(reader.R)
	if err != nil {
		t.Fatalf("read CGI body: %v", err)
	}
	if contentType := headers.Get("Content-Type"); contentType != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", contentType)
	}
	if len(body) == 0 {
		t.Fatal("empty CGI body")
	}
	return cgiResponse{status: status, body: body}
}
