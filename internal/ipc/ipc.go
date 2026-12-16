// Package ipc connects the helper commands that steps run (paner prompt,
// paner status, paner set, paner askpass) to the paner process running them,
// over a Unix socket. Each connection carries one JSON request and one JSON
// response.
package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"

	"github.com/acristoffers/paner/internal/prompt"
)

// Environment variables given to every step.
const (
	EnvSocket = "PANER_SOCKET"
	EnvToken  = "PANER_TOKEN"
)

// Request kinds.
const (
	KindPrompt  = "prompt"
	KindAskpass = "askpass"
	KindNote    = "note"
	KindSkip    = "skip"
	KindFail    = "fail"
	KindSet     = "set"
)

// Request comes from a helper command. Token identifies the step it runs in.
type Request struct {
	Token    string           `json:"token"`
	Kind     string           `json:"kind"`
	Question *prompt.Question `json:"question,omitempty"`
	// Text is a note or reason, or the askpass prompt.
	Text  string `json:"text,omitempty"`
	Key   string `json:"key,omitempty"`
	Value string `json:"value,omitempty"`
}

// Response answers a request.
type Response struct {
	Value     string `json:"value,omitempty"`
	Error     string `json:"error,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// Handler answers requests. Its context ends when the client goes away or the server closes.
type Handler func(context.Context, Request) Response

// Server listens on a Unix socket.
type Server struct {
	ln      net.Listener
	handler Handler
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// Listen creates the socket at path, readable only by the user, and serves it.
func Listen(path string, handler Handler) (*Server, error) {
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{ln: ln, handler: handler, ctx: ctx, cancel: cancel}
	s.wg.Go(s.serve)
	return s, nil
}

func (s *Server) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.wg.Go(func() { s.handle(conn) })
	}
}

func (s *Server) handle(conn net.Conn) {
	defer conn.Close()
	var req Request
	dec := json.NewDecoder(conn)
	if err := dec.Decode(&req); err != nil {
		_ = json.NewEncoder(conn).Encode(Response{Error: "bad request: " + err.Error()})
		return
	}

	// The client sends nothing more: a read ends when it goes away.
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	go func() {
		buf := make([]byte, 1)
		_, _ = conn.Read(buf)
		cancel()
	}()

	resp := s.handler(ctx, req)
	_ = json.NewEncoder(conn).Encode(resp)
}

// Close stops the server, withdraws the pending requests and removes the socket.
func (s *Server) Close() error {
	s.cancel()
	err := s.ln.Close()
	s.wg.Wait()
	return err
}

// ErrNotRunning means the helper does not run inside a paner step.
var ErrNotRunning = errors.New("not running inside paner")

// Call sends a request to the paner process of the environment and waits for its response.
func Call(req Request) (Response, error) {
	path := os.Getenv(EnvSocket)
	if path == "" {
		return Response{}, ErrNotRunning
	}
	if req.Token == "" {
		req.Token = os.Getenv(EnvToken)
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		return Response{}, fmt.Errorf("cannot reach paner: %w", err)
	}
	defer conn.Close()
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return Response{}, err
	}
	var resp Response
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return Response{}, fmt.Errorf("no response from paner: %w", err)
	}
	return resp, nil
}
