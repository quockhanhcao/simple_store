package httpx

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

// newTestEngine wires the real middleware stack around test routes and captures logs as JSON.
func newTestEngine(t *testing.T) (*gin.Engine, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	r := gin.New()
	r.HandleMethodNotAllowed = true
	r.Use(RequestID(), AccessLog(logger), Recovery(logger), ErrorHandler(logger, nil))
	r.NoMethod(func(c *gin.Context) { Abort(c, ErrMethodNotAllowed) })
	r.NoRoute(func(c *gin.Context) { Abort(c, ErrNotFound) })

	r.GET("/ok", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/panic", func(c *gin.Context) { panic("boom") })
	r.GET("/panic-after-write", func(c *gin.Context) {
		c.String(http.StatusOK, "partial")
		c.Writer.Flush()
		panic("boom")
	})
	r.GET("/not-found", func(c *gin.Context) { Abort(c, ErrNotFound) })
	r.GET("/wrapped-not-found", func(c *gin.Context) { Abort(c, errWrap(ErrNotFound)) })
	r.GET("/internal", func(c *gin.Context) { Abort(c, errors.New("db password is hunter2")) })
	r.GET("/error-after-write", func(c *gin.Context) {
		c.String(http.StatusOK, "already sent")
		Abort(c, errors.New("too late"))
	})
	r.POST("/body", MaxBody(10), func(c *gin.Context) {
		if _, err := io.ReadAll(c.Request.Body); err != nil {
			if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
				c.Status(http.StatusRequestEntityTooLarge)
				return
			}
			Abort(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
	return r, &logs
}

func errWrap(err error) error { return &wrapErr{err} }

type wrapErr struct{ err error }

func (w *wrapErr) Error() string { return "wrapped: " + w.err.Error() }
func (w *wrapErr) Unwrap() error { return w.err }

// logLines decodes every JSON log line so tests assert on fields, not on text.
func logLines(t *testing.T, logs *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(logs.Bytes()))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20) // stack traces make long lines
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("log line is not JSON: %v (%q)", err, sc.Text())
		}
		lines = append(lines, m)
	}
	return lines
}

// linesWithMsg returns the log lines whose "msg" equals msg.
func linesWithMsg(t *testing.T, logs *bytes.Buffer, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range logLines(t, logs) {
		if l["msg"] == msg {
			out = append(out, l)
		}
	}
	return out
}

// accessLine returns the single "request" line, failing if there isn't exactly one.
func accessLine(t *testing.T, logs *bytes.Buffer) map[string]any {
	t.Helper()
	lines := linesWithMsg(t, logs, "request")
	if len(lines) != 1 {
		t.Fatalf("got %d access lines, want 1:\n%s", len(lines), logs)
	}
	return lines[0]
}

func decodeEnvelope(t *testing.T, body []byte) envelope {
	t.Helper()
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("body is not the envelope: %v (%q)", err, body)
	}
	return env
}

func serve(r http.Handler, method, path string, body io.Reader, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, body)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}
