//go:build !wasip1 || !wasm

package hostcall

import loader "loader.land/sdk"

func invoke(request, response []byte) (int32, error) { return 0, loader.ErrHostUnavailable }
