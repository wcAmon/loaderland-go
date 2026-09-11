//go:build go1.27 && goexperiment.jsonv2

package hostcall

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
)

// EncodeRequest retains v1 encoding semantics, including raw lexical spellings.
// The jsonv2-backed v1 Encoder only disables HTML escaping, not JS separators;
// disable both explicitly. Marshal emits no terminal encoder newline.
func EncodeRequest(value any) ([]byte, error) {
	return jsonv2.Marshal(value, json.DefaultOptionsV1(), jsontext.EscapeForHTML(false), jsontext.EscapeForJS(false))
}
