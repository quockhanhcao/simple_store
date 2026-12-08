package httpx

import (
	"net/http"
	"strings"
	"testing"
)

func TestErrorHandler(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, path   string
		wantStatus   int
		wantCode     string
		wantErrorLog bool
	}{
		{"APIError passes through", "/not-found", 404, "not_found", false},
		{"wrapped APIError is unwrapped", "/wrapped-not-found", 404, "not_found", false},
		{"plain error becomes internal", "/internal", 500, "internal", true},
		{"unknown route", "/nope", 404, "not_found", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, logs := newTestEngine(t)
			rec := serve(r, http.MethodGet, tt.path, nil, nil)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", ct)
			}
			if env := decodeEnvelope(t, rec.Body.Bytes()); env.Error.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", env.Error.Code, tt.wantCode)
			}
			failed := linesWithMsg(t, logs, "request failed")
			if tt.wantErrorLog != (len(failed) == 1) {
				t.Errorf("request failed lines = %d, want logged=%v", len(failed), tt.wantErrorLog)
			}
		})
	}
}

func TestErrorHandler_InternalDetailsStayInTheLog(t *testing.T) {
	t.Parallel()
	r, logs := newTestEngine(t)
	rec := serve(r, http.MethodGet, "/internal", nil, nil)

	if strings.Contains(rec.Body.String(), "hunter2") {
		t.Errorf("internal error leaked into the body: %s", rec.Body)
	}
	if !strings.Contains(logs.String(), "hunter2") {
		t.Errorf("internal error not logged: %s", logs)
	}
	failed := linesWithMsg(t, logs, "request failed")
	if len(failed) != 1 || failed[0]["request_id"] != rec.Header().Get(HeaderRequestID) {
		t.Errorf("want one request failed line with the response's request_id, got %v", failed)
	}
}

func TestErrorHandler_AfterWriteLeavesBodyAlone(t *testing.T) {
	t.Parallel()
	r, logs := newTestEngine(t)
	rec := serve(r, http.MethodGet, "/error-after-write", nil, nil)

	if rec.Code != http.StatusOK || rec.Body.String() != "already sent" {
		t.Errorf("got %d %q, want 200 \"already sent\"", rec.Code, rec.Body)
	}
	if n := len(linesWithMsg(t, logs, "error after response started")); n != 1 {
		t.Errorf("got %d 'error after response started' lines, want 1", n)
	}
}
