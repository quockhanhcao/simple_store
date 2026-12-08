package httpx

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestRecovery_PanicBecomes500JSON(t *testing.T) {
	t.Parallel()
	r, logs := newTestEngine(t)
	rec := serve(r, http.MethodGet, "/panic", nil, nil)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if env := decodeEnvelope(t, rec.Body.Bytes()); env.Error.Code != "internal" {
		t.Errorf("code = %q, want internal", env.Error.Code)
	}
	if strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("panic value leaked into the body: %s", rec.Body)
	}
	panics := linesWithMsg(t, logs, "panic")
	if len(panics) != 1 || panics[0]["stack"] == "" {
		t.Errorf("want one panic line with a stack, got %v", panics)
	}
	if line := accessLine(t, logs); line["status"] != float64(500) || line["completed"] != true {
		t.Errorf("access line = %v, want status 500, completed true", line)
	}
}

func TestRecovery_KeepsServing(t *testing.T) {
	t.Parallel()
	r, _ := newTestEngine(t)
	for _, tc := range []struct {
		path string
		want int
	}{{"/panic", 500}, {"/ok", 200}, {"/panic", 500}} {
		if rec := serve(r, http.MethodGet, tc.path, nil, nil); rec.Code != tc.want {
			t.Errorf("GET %s = %d, want %d", tc.path, rec.Code, tc.want)
		}
	}
}

func TestRecovery_PanicAfterWriteAborts(t *testing.T) {
	t.Parallel()
	r, logs := newTestEngine(t)

	var got any
	func() {
		defer func() { got = recover() }()
		serve(r, http.MethodGet, "/panic-after-write", nil, nil)
	}()

	if got != http.ErrAbortHandler {
		t.Fatalf("recovered %v, want http.ErrAbortHandler", got)
	}
	if line := accessLine(t, logs); line["completed"] != false || line["level"] != "WARN" {
		t.Errorf("access line = %v, want completed false at WARN", line)
	}
}

func TestRequestID(t *testing.T) {
	t.Parallel()
	generated := regexp.MustCompile(`^[A-Z2-7]{26}$`) // rand.Text(): 26 base32 chars

	tests := []struct {
		name     string
		incoming string
		wantSame bool
	}{
		{"none sent: generated", "", false},
		{"valid: echoed", "abc-123", true},
		{"valid with dots and underscores", "trace_1.2", true},
		{"space and newline: replaced", "a b\n", false},
		{"too long: replaced", strings.Repeat("a", 65), false},
		{"exactly 64: echoed", strings.Repeat("a", 64), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, logs := newTestEngine(t)
			hdr := map[string]string{}
			if tt.incoming != "" {
				hdr[HeaderRequestID] = tt.incoming
			}
			rec := serve(r, http.MethodGet, "/ok", nil, hdr)

			id := rec.Header().Get(HeaderRequestID)
			if tt.wantSame && id != tt.incoming {
				t.Errorf("id = %q, want the incoming %q", id, tt.incoming)
			}
			if !tt.wantSame && !generated.MatchString(id) {
				t.Errorf("id = %q, want a freshly generated one", id)
			}
			if line := accessLine(t, logs); line["request_id"] != id {
				t.Errorf("logged request_id = %v, header = %q", line["request_id"], id)
			}
		})
	}
}

func TestAccessLog(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, method, path string
		wantStatus         int
		wantRoute          string
	}{
		{"ok", http.MethodGet, "/ok", 200, "/ok"},
		{"handler 404", http.MethodGet, "/not-found", 404, "/not-found"},
		{"no route", http.MethodGet, "/nope", 404, ""},
		{"wrong method", http.MethodPost, "/ok", 405, ""},
		{"internal error", http.MethodGet, "/internal", 500, "/internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, logs := newTestEngine(t)
			rec := serve(r, tt.method, tt.path, nil, nil)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			line := accessLine(t, logs)
			checks := map[string]any{
				"method": tt.method, "path": tt.path, "route": tt.wantRoute,
				"status": float64(tt.wantStatus), "bytes": float64(rec.Body.Len()), "completed": true,
			}
			for k, want := range checks {
				if line[k] != want {
					t.Errorf("%s = %v, want %v", k, line[k], want)
				}
			}
			if _, ok := line["duration"]; !ok {
				t.Error("no duration field")
			}
		})
	}
}

func TestMaxBody(t *testing.T) {
	t.Parallel()
	r, _ := newTestEngine(t)
	if rec := serve(r, http.MethodPost, "/body", strings.NewReader("0123456789"), nil); rec.Code != http.StatusNoContent {
		t.Errorf("10-byte body: status = %d, want 204", rec.Code)
	}
	if rec := serve(r, http.MethodPost, "/body", strings.NewReader(strings.Repeat("x", 20)), nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("20-byte body: status = %d, want 413", rec.Code)
	}
}

func TestValidRequestID(t *testing.T) {
	t.Parallel()
	for id, want := range map[string]bool{
		"": false, "a": true, "A-z_0.9": true, "a b": false, "a/b": false, "é": false,
		strings.Repeat("x", 64): true, strings.Repeat("x", 65): false,
	} {
		if got := validRequestID(id); got != want {
			t.Errorf("validRequestID(%q) = %v, want %v", id, got, want)
		}
	}
}
