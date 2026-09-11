//go:build wasip1 && wasm

package hostcall

import (
	"runtime"
	"unsafe"
)

//go:wasmimport loader_v1 call
func importedCall(reqPtr, reqLen, respPtr, respCap uint32) int32

func invoke(request, response []byte) (int32, error) {
	// Both backing arrays are nonempty and pinned across the synchronous host
	// import. Offsets never escape this package or survive the call.
	var pins runtime.Pinner
	pins.Pin(&request[0])
	pins.Pin(&response[0])
	defer pins.Unpin()
	n := importedCall(uint32(uintptr(unsafe.Pointer(&request[0]))), uint32(len(request)), uint32(uintptr(unsafe.Pointer(&response[0]))), uint32(len(response)))
	runtime.KeepAlive(request)
	runtime.KeepAlive(response)
	return n, nil
}
