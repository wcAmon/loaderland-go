# loader.land Go SDK

This repository contains the small Go SDK and executable example for loader.land Wasm applications. The root module is `loader.land/sdk`, and its package name is `loader`.

The SDK is alpha. The loader.land Wasm application runtime is still behind its platform feature gate; publishing this module does not announce P1 runtime availability. Static sites remain the currently available application format.

## Requirements

- Go 1.25 or newer
- A loader.land runtime that explicitly enables the `loader-cgi-v1` ABI

The release fixture is built with Go 1.27.1. CI also tests the latest Go 1.25.x and 1.27.x patch releases.

After `v0.1.0-alpha.1` is published, install that fixed version:

```sh
go get loader.land/sdk@v0.1.0-alpha.1
```

Do not use `@latest` for an alpha application build.

## API

```go
package main

import (
	"net/http"

	loader "loader.land/sdk"
)

func main() {
	err := loader.Serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = loader.JSON(w, http.StatusOK, map[string]string{"message": "hello"})
	}))
	if err != nil {
		panic(err)
	}
}
```

`Serve` handles the single CGI request supplied to a fresh WASI instance. It does not call `http.ListenAndServe` or open a network listener.

`JSON` marshals before writing headers, emits compact UTF-8 JSON plus a newline, and limits the complete response to 1 MiB. `DecodeJSON` accepts only `application/json` with an optional `charset` parameter, limits the request to 1 MiB, and rejects malformed JSON, unknown struct fields, and multiple JSON values.

Callers can classify validation failures with `errors.Is` and these sentinels:

- `ErrInvalidStatus`
- `ErrResponseTooLarge`
- `ErrRequestTooLarge`
- `ErrUnsupportedMediaType`
- `ErrInvalidJSON`
- `ErrWriteResponse`

Return a safe client message for these errors; do not expose wrapped decoder or marshaler details to visitors.

## Build the hello application

Pass an explicit output directory to the script:

```sh
./scripts/build-example.sh ./dist/hello
```

The directory receives exactly the three upload parts:

- `main.wasm` — a real `GOOS=wasip1 GOARCH=wasm` CGI executable
- `index.html` — the single frontend document
- `loader.json` — the `loader-cgi-v1` manifest

The HTML sends `X-Loader-Release` from its server-populated release meta value on API requests. A `409` response asks the visitor to reload and does not retry the POST.

## Limitations

This version has no router, database client, identity API, storage API, or Workspace API. Its production module uses only the Go standard library. The integration test module separately pins wazero to execute the real Wasm binary with a 64 MiB memory ceiling.

Run both test modules with:

```sh
go vet ./...
go test ./...
(cd integration && go test ./...)
```
