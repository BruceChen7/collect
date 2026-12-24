package mcpserver

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const defaultDrainTimeout = 30 * time.Second

type stdioOptions struct {
	drainTimeout time.Duration
	maxLineBytes int
}

// StdioTransport reads newline-delimited JSON-RPC from reader and writes to
// writer. On EOF it waits up to defaultDrainTimeout for responses to pending
// requests before ending the stream.
func StdioTransport(reader io.ReadCloser, writer io.WriteCloser) mcp.Transport {
	return newStdioTransport(reader, writer, stdioOptions{
		drainTimeout: defaultDrainTimeout,
		maxLineBytes: mcp.DefaultMaxLineLength,
	})
}

func newStdioTransport(reader io.ReadCloser, writer io.WriteCloser, opts stdioOptions) mcp.Transport {
	if opts.drainTimeout <= 0 {
		opts.drainTimeout = defaultDrainTimeout
	}
	if opts.maxLineBytes <= 0 {
		opts.maxLineBytes = mcp.DefaultMaxLineLength
	}
	tracker := newPendingTracker()
	return &mcp.IOTransport{
		Reader: &drainingReader{
			src:          bufio.NewReader(reader),
			closer:       reader,
			tracker:      tracker,
			drainTimeout: opts.drainTimeout,
			maxLineBytes: opts.maxLineBytes,
		},
		Writer: &drainingWriter{dst: writer, tracker: tracker},
	}
}

type drainingReader struct {
	src          *bufio.Reader
	closer       io.Closer
	tracker      *pendingTracker
	drainTimeout time.Duration
	maxLineBytes int
	buf          []byte
	eof          bool
	err          error
}

func (r *drainingReader) Read(p []byte) (int, error) {
	for len(r.buf) == 0 {
		if r.eof {
			r.drain()
			return 0, io.EOF
		}
		if r.err != nil {
			return 0, r.err
		}
		line, err := r.readLine()
		if len(line) > 0 {
			r.buf = line
			r.tracker.observeInput(line)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				r.eof = true
			} else {
				r.err = err
				r.tracker.close()
			}
		}
		if len(r.buf) == 0 && r.eof {
			r.drain()
			return 0, io.EOF
		}
		if len(r.buf) == 0 && r.err != nil {
			return 0, r.err
		}
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

func (r *drainingReader) readLine() ([]byte, error) {
	var line []byte
	for {
		frag, err := r.src.ReadSlice('\n')
		if len(line)+len(frag) > r.maxLineBytes {
			return nil, fmt.Errorf("stdio message exceeds %d bytes", r.maxLineBytes)
		}
		line = append(line, frag...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return line, err
	}
}

func (r *drainingReader) drain() {
	if !r.tracker.wait(r.drainTimeout) {
		r.tracker.close()
	}
}

func (r *drainingReader) Close() error {
	r.tracker.close()
	return r.closer.Close()
}

type drainingWriter struct {
	dst     io.WriteCloser
	tracker *pendingTracker
	mu      sync.Mutex
	buf     []byte
}

func (w *drainingWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	if n > 0 {
		w.mu.Lock()
		w.buf = append(w.buf, p[:n]...)
		w.consumeLines()
		w.mu.Unlock()
	}
	if err != nil || n != len(p) {
		w.tracker.close()
	}
	return n, err
}

func (w *drainingWriter) consumeLines() {
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			return
		}
		line := bytes.TrimSpace(w.buf[:i])
		w.buf = w.buf[i+1:]
		if len(line) > 0 {
			w.tracker.observeOutput(line)
		}
	}
}

func (w *drainingWriter) Close() error {
	w.tracker.close()
	return w.dst.Close()
}

type pendingTracker struct {
	mu       sync.Mutex
	pending  map[string]int
	total    int
	idle     chan struct{}
	closed   bool
	closedCh chan struct{}
}

type rpcEnvelope struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

func newPendingTracker() *pendingTracker {
	idle := make(chan struct{})
	close(idle)
	return &pendingTracker{
		pending:  map[string]int{},
		idle:     idle,
		closedCh: make(chan struct{}),
	}
}

func (t *pendingTracker) observeInput(line []byte) {
	var msg rpcEnvelope
	if json.Unmarshal(bytes.TrimSpace(line), &msg) != nil {
		return
	}
	if msg.Method == "notifications/cancelled" {
		var params struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(msg.Params, &params) == nil {
			if id := canonicalRPCID(params.RequestID); id != "" {
				t.remove(id)
			}
		}
		return
	}
	if id := canonicalRPCID(msg.ID); msg.Method != "" && id != "" {
		t.add(id)
	}
}

func (t *pendingTracker) observeOutput(line []byte) {
	var msg rpcEnvelope
	if json.Unmarshal(bytes.TrimSpace(line), &msg) != nil {
		return
	}
	id := canonicalRPCID(msg.ID)
	if id == "" || msg.Method != "" {
		return
	}
	if hasJSONValue(msg.Result) || hasJSONValue(msg.Error) {
		t.remove(id)
	}
}

func (t *pendingTracker) add(id string) {
	t.mu.Lock()
	if !t.closed {
		if t.total == 0 {
			t.idle = make(chan struct{})
		}
		t.pending[id]++
		t.total++
	}
	t.mu.Unlock()
}

func (t *pendingTracker) remove(id string) {
	t.mu.Lock()
	if n := t.pending[id]; n > 0 {
		if n == 1 {
			delete(t.pending, id)
		} else {
			t.pending[id] = n - 1
		}
		t.total--
		if t.total == 0 {
			close(t.idle)
		}
	}
	t.mu.Unlock()
}

func (t *pendingTracker) wait(timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		t.mu.Lock()
		if t.total == 0 {
			t.mu.Unlock()
			return true
		}
		if t.closed {
			t.mu.Unlock()
			return false
		}
		idle, closed := t.idle, t.closedCh
		t.mu.Unlock()
		select {
		case <-idle:
		case <-closed:
			return false
		case <-timer.C:
			return false
		}
	}
}

func (t *pendingTracker) close() {
	t.mu.Lock()
	if !t.closed {
		t.closed = true
		close(t.closedCh)
	}
	t.mu.Unlock()
}

func canonicalRPCID(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	return s
}

func hasJSONValue(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "null"
}
