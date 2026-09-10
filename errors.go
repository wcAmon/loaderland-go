package loader

import "errors"

// MaxJSONBytes is the maximum encoded JSON request or response size. Response
// sizes include the trailing newline written by JSON.
const MaxJSONBytes = 1 << 20

var (
	// ErrInvalidStatus indicates that JSON was given a status outside its
	// supported ranges, or a status that cannot carry a response body.
	ErrInvalidStatus = errors.New("loader: invalid JSON response status")
	// ErrResponseTooLarge indicates that an encoded JSON response exceeds
	// MaxJSONBytes, including its trailing newline.
	ErrResponseTooLarge = errors.New("loader: JSON response too large")
	// ErrRequestTooLarge indicates that a JSON request body exceeds MaxJSONBytes.
	ErrRequestTooLarge = errors.New("loader: JSON request too large")
	// ErrUnsupportedMediaType indicates that a request is not application/json.
	ErrUnsupportedMediaType = errors.New("loader: unsupported media type")
	// ErrInvalidJSON indicates malformed JSON, an unknown struct field, or more
	// than one JSON value in a request body.
	ErrInvalidJSON = errors.New("loader: invalid JSON")
	// ErrWriteResponse indicates that the response writer rejected encoded JSON.
	ErrWriteResponse = errors.New("loader: write JSON response")
)
