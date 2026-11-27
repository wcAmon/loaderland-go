# loader.land Go SDK

This repository contains the small Go SDK and executable example for loader.land Wasm applications. The root module is `loader.land/sdk`, and its package name is `loader`.

The SDK is alpha. Runtime availability is controlled independently by the platform: applications require APPS_ENABLED, and identity/storage require P2_ENABLED, matching release declarations and live owner grants. Publishing this module does not enable those platform flags. Check the target platform before deploying; Workspace APIs are not available.

## Requirements

- Go 1.25 or newer
- A loader.land runtime that explicitly enables the `loader-cgi-v1` ABI

The release fixture is built with Go 1.27.1. CI also tests the latest Go 1.25.x and 1.27.x patch releases.

Install the fixed `v0.1.0-alpha.4` release:

```sh
go get loader.land/sdk@v0.1.0-alpha.4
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

This version has no router, direct database client, or Workspace API. Its production module uses only the Go standard library. The integration test module separately pins wazero to execute the real Wasm binary with a 64 MiB memory ceiling.

Run both test modules with:

```sh
go vet ./...
go test ./...
(cd integration && go test ./...)
```

## Identity and storage (P2 hosts)

`loader.land/sdk/identity` and `loader.land/sdk/storage` use the synchronous
`loader_v1.call` host import when built with `GOOS=wasip1 GOARCH=wasm` on Go 1.25
or later. Existing root `Serve`, `JSON` and `DecodeJSON` APIs are unchanged.
These packages require a P2-enabled host and the release's corresponding
`identity.read`, `storage.read`, or `storage.write` capability plus a current
owner grant. On native builds they return `loader.ErrHostUnavailable`.

```go
principal, err := identity.Current()
record, err := storage.Get("events", "main")
page, err := storage.List("events", storage.ListOptions{Limit: 20})
result, err := storage.Batch(storage.Mutation{
    Kind: storage.Put, Collection: "events", Key: "main",
    Value: json.RawMessage(`{"remaining":1}`), ExpectedVersion: record.Version,
})
```

`Principal.ID` is opaque and app-local. Authorized anonymous identity succeeds
with `Authenticated=false`, empty ID and `IsOwner=false`; missing identity
capability is an error. Authority comes from the host, with no caller-supplied
application, user or role identifiers.

`identity.Full()` (alpha.4) returns a `Context`: the same `Principal` plus
`ActorKind`, `MemberID`, `ProjectID` and `SiteID`. `ProjectID` is the owner's
account space, the same for every site of the account, so key per-site data by
`SiteID`. On a member session `ActorKind` is `"member"` and `MemberID` is set.
Fields the platform does not send are empty, and fields this SDK does not know
are ignored. It sends `{"full":true}`, which needs a platform that understands
it; `identity.Current()` still sends `{}` and accepts exactly three fields.

```go
ctx, err := identity.Full()
key := ctx.SiteID + "/" + ctx.ID
```

Collections and keys are nonempty UTF8 strings of at most 128 bytes, without
C0 or DEL controls. Slash is ordinary data. Values are UTF8 JSON of at most
16 KiB; duplicate decoded object names are rejected even inside nested values.
`null` is a valid stored value. Returned `Record.Value` preserves the host's
JSON wire bytes, which can exceed 16 KiB when the host escapes HTML characters
or U+2028/U+2029. The SDK bounds that wire value at six times 16 KiB and checks
that its smallest possible stored representation is at most 16 KiB; only the
host can enforce the exact stored lexical size because literal and already
escaped spellings can produce identical replies. The full reply remains
bounded at 1 MiB. Re-submitting an expanded `Record.Value` to Batch is still
subject to Batch's 16 KiB input limit; values and numbers are never silently
normalized by the SDK. A batch has 1–16 distinct collection/key targets,
an explicit `ExpectedVersion` on every mutation, and a full pre-normalization
request limit of 64 KiB. Version zero means absent. Delete omits `Value` and
requires a matching present version. Failed batches consume no versions; delete
and recreate continue the monotonically increasing app version sequence.

List's zero `Limit` defaults to 20; 1–100 is accepted and other values return a
local `HostError` with code `invalid_request`. Pagination uses UTF8 byte key order
without Unicode normalization. Pass `NextCursor` unchanged with the same
collection and prefix. Pages are best-effort keyset reads across concurrent
writes, not a snapshot spanning calls.

Use `errors.Is` with `loader.ErrCapabilityDenied`, `ErrNotFound`, `ErrConflict`,
`ErrQuotaExceeded`, `ErrHostCallLimit`, and `ErrDeadline`. Domain codes
`invalid_request`, `unauthenticated`, `internal`, and future unknown codes remain
`*loader.HostError`; inspect their `Code` with `errors.As`. Malformed host
protocols, negative ABI returns and invalid response lengths return
`ErrInvalidABI`. The SDK never retries or starts a goroutine for a host call.
The host enforces 16 calls per execution and its original execution deadline,
including time spent waiting for host operations. GET and HEAD cannot write.
After a lost execution, use an authoritative read to reconcile uncertain effects.

The SDK's production dependency graph remains standard-library-only. The
separate `integration` module compiles a public-API fixture, checks the exact
`loader_v1.call(i32,i32,i32,i32)->i32` import, and executes the actual imported
function with bounded Wasm memory. Platform native staging additionally executes
that same fixture against the isolated worker and real identity/storage service.
