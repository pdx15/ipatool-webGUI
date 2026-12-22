package cmd

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// guiMCPServer exposes the same App Store tools as `ipatool mcp` over the
// Streamable HTTP transport while the GUI is running. It deliberately binds to
// loopback only: these tools can download apps and acquire free licenses.
type guiMCPServer struct {
	mu sync.Mutex

	server   *http.Server
	listener net.Listener
	endpoint string
	lastErr  string

	newServer func() *mcp.Server
}

type guiMCPServerStatus struct {
	Running  bool   `json:"running"`
	Endpoint string `json:"endpoint,omitempty"`
	Error    string `json:"error,omitempty"`
}

func newGUIMCPServer(newServer func() *mcp.Server) *guiMCPServer {
	return &guiMCPServer{newServer: newServer}
}

func (s *guiMCPServer) status() guiMCPServerStatus {
	s.mu.Lock()
	defer s.mu.Unlock()

	return guiMCPServerStatus{
		Running:  s.server != nil,
		Endpoint: s.endpoint,
		Error:    s.lastErr,
	}
}

func (s *guiMCPServer) start() (guiMCPServerStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.server != nil {
		return guiMCPServerStatus{Running: true, Endpoint: s.endpoint}, nil
	}
	if s.newServer == nil {
		return guiMCPServerStatus{}, errors.New("MCP server is not configured")
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		s.lastErr = err.Error()
		return guiMCPServerStatus{}, fmt.Errorf("failed to start MCP server: %w", err)
	}

	mcpServer := s.newServer()
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return mcpServer
	}, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpHandler)

	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	port := listener.Addr().(*net.TCPAddr).Port
	s.server = server
	s.listener = listener
	s.endpoint = "http://127.0.0.1:" + strconv.Itoa(port) + "/mcp"
	s.lastErr = ""

	go func() {
		serveErr := server.Serve(listener)
		if serveErr == nil || errors.Is(serveErr, http.ErrServerClosed) {
			return
		}

		s.mu.Lock()
		defer s.mu.Unlock()
		if s.server == server {
			s.server = nil
			s.listener = nil
			s.endpoint = ""
			s.lastErr = serveErr.Error()
		}
	}()

	return guiMCPServerStatus{Running: true, Endpoint: s.endpoint}, nil
}

func (s *guiMCPServer) stop() error {
	s.mu.Lock()
	server := s.server
	if server == nil {
		s.endpoint = ""
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		_ = server.Close()
		s.mu.Lock()
		if s.server == server {
			s.server = nil
			s.listener = nil
			s.endpoint = ""
		}
		s.mu.Unlock()
		return fmt.Errorf("failed to stop MCP server: %w", err)
	}

	s.mu.Lock()
	if s.server == server {
		s.server = nil
		s.listener = nil
		s.endpoint = ""
	}
	s.mu.Unlock()

	return nil
}

var guiMCP = newGUIMCPServer(func() *mcp.Server {
	return newMCPServer(dependencies.AppStore)
})

func handleAPIMCPStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	jsonResponse(w, http.StatusOK, guiMCP.status())
}

func handleAPIMCPStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	status, err := guiMCP.start()
	if err != nil {
		jsonError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	jsonResponse(w, http.StatusOK, status)
}

func handleAPIMCPStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := guiMCP.stop(); err != nil {
		jsonError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	jsonResponse(w, http.StatusOK, guiMCP.status())
}
