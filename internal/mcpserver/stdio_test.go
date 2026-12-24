package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestStdioTransportDrainsResponsesBeforeEOF(t *testing.T) {
	cat := seedCatalog(t)
	server := NewServer(cat, "test")
	meta := `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"pipe","version":"1"}}`
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{` + meta + `}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{` + meta + `,"name":"search_items","arguments":{"query":"needleword"}}}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	tr := StdioTransport(io.NopCloser(strings.NewReader(input)), bufferWriteCloser{&out})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, tr) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("server did not exit after stdin EOF")
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("responses = %d lines, want 2: %q", len(lines), out.String())
	}
	for i, line := range lines {
		var resp struct {
			ID     int            `json:"id"`
			Result map[string]any `json:"result"`
			Error  any            `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("response %d: %v", i, err)
		}
		if resp.ID != i+1 || resp.Error != nil || resp.Result == nil {
			t.Fatalf("response %d = %+v", i, resp)
		}
	}
	var call struct {
		StructuredContent map[string]any `json:"structuredContent"`
	}
	for _, line := range lines {
		var msg struct {
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(msg.Result, &call); err != nil {
			t.Fatal(err)
		}
		if call.StructuredContent != nil {
			if call.StructuredContent["total"] != float64(2) {
				t.Fatalf("search total = %v, want 2", call.StructuredContent["total"])
			}
			return
		}
	}
	t.Fatal("tools/call response missing structuredContent")
}

func TestStdioTransportEOFWithoutPendingExits(t *testing.T) {
	cat := seedCatalog(t)
	server := NewServer(cat, "test")
	var out bytes.Buffer
	tr := StdioTransport(io.NopCloser(strings.NewReader("")), bufferWriteCloser{&out})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := server.Run(ctx, tr); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("empty input wrote %q", out.String())
	}
}

type bufferWriteCloser struct{ *bytes.Buffer }

func (bufferWriteCloser) Close() error { return nil }

func TestPendingTrackerCountsDuplicateIDsAndTimesOut(t *testing.T) {
	tr := newPendingTracker()
	tr.add("1")
	tr.add("1")
	tr.remove("1")
	if tr.wait(20 * time.Millisecond) {
		t.Fatal("tracker drained after one of two duplicate IDs was removed")
	}
	tr.remove("1")
	if !tr.wait(time.Second) {
		t.Fatal("tracker did not drain after both duplicate IDs completed")
	}

	tr.add("2")
	if tr.wait(10 * time.Millisecond) {
		t.Fatal("tracker drained with pending request")
	}
	tr.close()
	if tr.wait(time.Second) {
		t.Fatal("tracker wait should report abort after close")
	}
}

func TestDrainingReaderTimesOutPendingEOF(t *testing.T) {
	tr := newPendingTracker()
	tr.add("1")
	r := &drainingReader{
		src:          bufio.NewReader(strings.NewReader("")),
		tracker:      tr,
		drainTimeout: 20 * time.Millisecond,
		maxLineBytes: 1024,
	}
	start := time.Now()
	if _, err := r.Read(make([]byte, 16)); !errors.Is(err, io.EOF) {
		t.Fatalf("Read err = %v, want EOF", err)
	}
	if elapsed := time.Since(start); elapsed < 15*time.Millisecond || elapsed > time.Second {
		t.Fatalf("drain timeout elapsed = %v, want bounded timeout", elapsed)
	}
}

func TestDrainingReaderRejectsOversizedLine(t *testing.T) {
	r := &drainingReader{
		src:          bufio.NewReader(strings.NewReader("123456789\n")),
		tracker:      newPendingTracker(),
		drainTimeout: time.Second,
		maxLineBytes: 4,
	}
	if _, err := r.Read(make([]byte, 16)); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("Read err = %v, want oversized line error", err)
	}
}

func TestDrainingWriterErrorAbortsDrain(t *testing.T) {
	tr := newPendingTracker()
	tr.add("1")
	w := &drainingWriter{dst: failingWriteCloser{}, tracker: tr}
	if _, err := w.Write([]byte("response")); err == nil {
		t.Fatal("Write succeeded, want error")
	}
	if tr.wait(time.Second) {
		t.Fatal("drain did not abort after writer error")
	}
}

type failingWriteCloser struct{}

func (failingWriteCloser) Write([]byte) (int, error) { return 0, errors.New("write failed") }
func (failingWriteCloser) Close() error              { return nil }
