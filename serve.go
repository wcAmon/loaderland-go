package loader

import (
	"net/http"
	"net/http/cgi"
)

// Serve handles one CGI request using handler. It does not open a listener.
func Serve(handler http.Handler) error {
	return cgi.Serve(handler)
}
