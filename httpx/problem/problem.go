package problem

import (
	"encoding/json"
	"net/http"
)

const (
	ContentType = "application/problem+json"
	AboutBlank  = "about:blank"
)

type FieldError struct {
	Field  string `json:"field"`
	Detail string `json:"detail"`
}

type Details struct {
	Type     string       `json:"type"`
	Title    string       `json:"title"`
	Status   int          `json:"status"`
	Detail   string       `json:"detail,omitempty"`
	Instance string       `json:"instance,omitempty"`
	Errors   []FieldError `json:"errors,omitempty"`
}

func Write(w http.ResponseWriter, d Details) {
	if d.Type == "" {
		d.Type = AboutBlank
	}
	if d.Status == 0 {
		d.Status = http.StatusInternalServerError
	}
	w.Header().Set("Content-Type", ContentType)
	w.WriteHeader(d.Status)
	_ = json.NewEncoder(w).Encode(d)
}
