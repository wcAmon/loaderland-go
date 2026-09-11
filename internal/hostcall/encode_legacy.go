//go:build !go1.27 || !goexperiment.jsonv2

package hostcall

import (
	"bytes"
	"encoding/json"
)

// EncodeRequest preserves validated raw value spellings while compacting JSON.
// The legacy encoder's one terminal newline is not part of the wire request.
func EncodeRequest(value any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return out.Bytes()[:out.Len()-1], nil
}
