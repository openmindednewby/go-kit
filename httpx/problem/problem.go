package problem

import "net/http"

const ContentType = "application/problem+json"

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

func Write(w http.ResponseWriter, _ Details) {
	w.WriteHeader(http.StatusNotImplemented)
}
