package problem_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openmindednewby/go-kit/httpx/problem"
)

func TestWrite_WithDetails_WritesStatusContentTypeAndBody(t *testing.T) {
	rec := httptest.NewRecorder()
	in := problem.Details{Type: "https://finora.test/problems/validation", Title: "invalid", Status: http.StatusBadRequest,
		Errors: []problem.FieldError{{Field: "label", Detail: "required"}}}

	problem.Write(rec, in)

	var got problem.Details
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if rec.Code != http.StatusBadRequest || rec.Header().Get("Content-Type") != problem.ContentType {
		t.Fatalf("status %d content-type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if got.Title != "invalid" || got.Status != http.StatusBadRequest || len(got.Errors) != 1 || got.Errors[0].Field != "label" {
		t.Fatalf("body = %+v", got)
	}
}

func TestWrite_WithoutType_WritesAboutBlank(t *testing.T) {
	rec := httptest.NewRecorder()

	problem.Write(rec, problem.Details{Title: "Unauthorized", Status: http.StatusUnauthorized})

	var got problem.Details
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Type != "about:blank" {
		t.Fatalf("type = %q, err %v; want about:blank", got.Type, err)
	}
}

func TestWrite_WithoutStatus_Writes500(t *testing.T) {
	rec := httptest.NewRecorder()

	problem.Write(rec, problem.Details{Title: "boom"})

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}
