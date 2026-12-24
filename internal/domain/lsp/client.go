// Package lsp — client.go
// JSONRPCClient sends and receives LSP JSON-RPC 2.0 messages over a pair of
// io.ReadWriter streams (typically stdin/stdout of a language server process).
// The wire format uses the standard Content-Length header framing:
//
//	Content-Length: <n>\r\n\r\n<n bytes of JSON>
package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// rpcMessage is the raw JSON-RPC 2.0 envelope.
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("lsp rpc error %d: %s", e.Code, e.Message) }

// JSONRPCClient is a thread-safe LSP JSON-RPC client over stdio.
type JSONRPCClient struct {
	writeMu sync.Mutex
	writer  io.WriteCloser
	reader  *bufio.Reader
	nextID  atomic.Int64
	mu      sync.Mutex
	pending map[int64]chan rpcMessage
}

// NewJSONRPCClient creates a client using w for writes and r for reads.
// The caller is responsible for closing w (e.g. via Close or Shutdown).
func NewJSONRPCClient(w io.WriteCloser, r io.Reader) *JSONRPCClient {
	c := &JSONRPCClient{
		writer:  w,
		reader:  bufio.NewReader(r),
		pending: make(map[int64]chan rpcMessage),
	}
	go c.readLoop()
	return c
}

// Call sends a JSON-RPC request and blocks until the response arrives or ctx
// is cancelled. result must be a pointer; it is populated via json.Unmarshal.
func (c *JSONRPCClient) Call(ctx context.Context, method string, params, result any) error {
	id := c.nextID.Add(1)

	p, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("lsp client: marshal params: %w", err)
	}

	msg := rpcMessage{JSONRPC: "2.0", ID: &id, Method: method, Params: p}
	ch := make(chan rpcMessage, 1)

	c.mu.Lock()
	c.pending[id] = ch
	c.mu.Unlock()

	if err := c.send(msg); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return err
	}

	select {
	case resp := <-ch:
		if resp.Error != nil {
			return resp.Error
		}
		if result != nil && resp.Result != nil {
			return json.Unmarshal(resp.Result, result)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	}
}

// Notify sends a JSON-RPC notification (no response expected).
func (c *JSONRPCClient) Notify(method string, params any) error {
	p, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("lsp client: marshal notify params: %w", err)
	}
	return c.send(rpcMessage{JSONRPC: "2.0", Method: method, Params: p})
}

// Close closes the underlying writer (stdin of the server process). This
// signals the server to exit, which will eventually EOF the reader and cause
// readLoop to drain pending calls with an error and exit.
func (c *JSONRPCClient) Close() error {
	return c.writer.Close()
}

// send serialises msg and writes it with Content-Length framing.
func (c *JSONRPCClient) send(msg rpcMessage) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("lsp client: marshal message: %w", err)
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if _, err := io.WriteString(c.writer, header); err != nil {
		return fmt.Errorf("lsp client: write header: %w", err)
	}
	if _, err := c.writer.Write(body); err != nil {
		return fmt.Errorf("lsp client: write body: %w", err)
	}
	return nil
}

// readLoop continuously reads messages from the reader and dispatches them
// to waiting Call goroutines. Exits when the reader returns io.EOF.
func (c *JSONRPCClient) readLoop() {
	for {
		msg, err := c.readMessage()
		if err != nil {
			// Reader closed — unblock all pending calls with an error response.
			c.mu.Lock()
			for id, ch := range c.pending {
				ch <- rpcMessage{Error: &rpcError{Code: -32700, Message: err.Error()}}
				delete(c.pending, id)
			}
			c.mu.Unlock()
			return
		}
		if msg.ID == nil {
			continue // notification — not handled here
		}
		c.mu.Lock()
		ch, ok := c.pending[*msg.ID]
		if ok {
			delete(c.pending, *msg.ID)
		}
		c.mu.Unlock()
		if ok {
			ch <- msg
		}
	}
}

// readMessage reads one Content-Length-framed JSON-RPC message.
func (c *JSONRPCClient) readMessage() (rpcMessage, error) {
	var contentLen int
	for {
		line, err := c.reader.ReadString('\n')
		if err != nil {
			return rpcMessage{}, err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if rest, ok := strings.CutPrefix(line, "Content-Length:"); ok {
			n, err := strconv.Atoi(strings.TrimSpace(rest))
			if err != nil {
				return rpcMessage{}, fmt.Errorf("lsp client: bad Content-Length: %w", err)
			}
			contentLen = n
		}
	}
	if contentLen == 0 {
		return rpcMessage{}, fmt.Errorf("lsp client: missing Content-Length")
	}
	buf := make([]byte, contentLen)
	if _, err := io.ReadFull(c.reader, buf); err != nil {
		return rpcMessage{}, fmt.Errorf("lsp client: read body: %w", err)
	}
	var msg rpcMessage
	if err := json.Unmarshal(buf, &msg); err != nil {
		return rpcMessage{}, fmt.Errorf("lsp client: unmarshal: %w", err)
	}
	return msg, nil
}
