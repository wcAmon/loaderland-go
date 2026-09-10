package main

import (
	"errors"
	"log"
	"net/http"

	loader "loader.land/sdk"
)

type message struct {
	Message string `json:"message"`
}

func main() {
	if err := loader.Serve(http.HandlerFunc(echo)); err != nil {
		log.Fatal(err)
	}
}

func echo(w http.ResponseWriter, r *http.Request) {
	var response message
	switch r.Method {
	case http.MethodGet:
		name := r.URL.Query().Get("name")
		if name == "" {
			name = "World"
		}
		response.Message = "Hello, " + name + "!"
	case http.MethodPost:
		if err := loader.DecodeJSON(r, &response); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, loader.ErrRequestTooLarge) {
				status = http.StatusRequestEntityTooLarge
			} else if errors.Is(err, loader.ErrUnsupportedMediaType) {
				status = http.StatusUnsupportedMediaType
			}
			writeJSON(w, status, message{Message: http.StatusText(status)})
			return
		}
	default:
		writeJSON(w, http.StatusMethodNotAllowed, message{Message: http.StatusText(http.StatusMethodNotAllowed)})
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	if err := loader.JSON(w, status, value); err != nil {
		log.Printf("write response: %v", err)
	}
}
