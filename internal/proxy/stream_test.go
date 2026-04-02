package proxy

import (
	"bytes"
	"net/http"
	"testing"
)

type flushWriter struct {
	header     http.Header
	buf        bytes.Buffer
	flushCount int
}

func (w *flushWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *flushWriter) Write(p []byte) (int, error) { return w.buf.Write(p) }
func (w *flushWriter) WriteHeader(int)             {}
func (w *flushWriter) Flush()                      { w.flushCount++ }

func TestStreamAndCapture(t *testing.T) {
	src := bytes.NewBufferString("data: one\n\ndata: two\n\n")
	w := &flushWriter{}

	captured, err := streamAndCapture(w, src)
	if err != nil {
		t.Fatalf("streamAndCapture error: %v", err)
	}
	if got := w.buf.String(); got != "data: one\n\ndata: two\n\n" {
		t.Fatalf("unexpected forwarded payload: %q", got)
	}
	if string(captured) != w.buf.String() {
		t.Fatalf("captured payload mismatch")
	}
	if w.flushCount == 0 {
		t.Fatalf("expected flush calls during stream forwarding")
	}
}
