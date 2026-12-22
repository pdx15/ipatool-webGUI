package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGUIMCPServerLifecycleAndStreamableHTTP(t *testing.T) {
	server := newGUIMCPServer(func() *mcp.Server {
		return mcp.NewServer(&mcp.Implementation{Name: "test-ipatool", Version: "1"}, nil)
	})
	t.Cleanup(func() {
		if err := server.stop(); err != nil {
			t.Errorf("stop MCP server during cleanup: %v", err)
		}
	})

	status, err := server.start()
	if err != nil {
		t.Fatalf("start MCP server: %v", err)
	}
	if !status.Running {
		t.Fatal("MCP server status is not running after start")
	}
	endpoint, err := url.Parse(status.Endpoint)
	if err != nil {
		t.Fatalf("parse MCP endpoint %q: %v", status.Endpoint, err)
	}
	if endpoint.Scheme != "http" || endpoint.Hostname() != "127.0.0.1" || endpoint.Path != "/mcp" || endpoint.Port() == "" {
		t.Fatalf("MCP endpoint is not a loopback Streamable HTTP URL: %q", status.Endpoint)
	}

	requestBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`
	request, err := http.NewRequest(http.MethodPost, status.Endpoint, strings.NewReader(requestBody))
	if err != nil {
		t.Fatalf("create MCP initialize request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatalf("send MCP initialize request: %v", err)
	}
	body, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil {
		t.Fatalf("read MCP initialize response: %v", readErr)
	}
	if closeErr != nil {
		t.Fatalf("close MCP initialize response: %v", closeErr)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("MCP initialize returned HTTP %d: %s", response.StatusCode, body)
	}
	var initialize map[string]any
	if err := json.Unmarshal(body, &initialize); err != nil {
		t.Fatalf("decode MCP initialize response: %v (%s)", err, body)
	}
	result, ok := initialize["result"].(map[string]any)
	if !ok {
		t.Fatalf("MCP initialize response has no result: %s", body)
	}
	serverInfo, ok := result["serverInfo"].(map[string]any)
	if !ok || serverInfo["name"] != "test-ipatool" {
		t.Fatalf("MCP initialize response has unexpected server info: %s", body)
	}

	if err := server.stop(); err != nil {
		t.Fatalf("stop MCP server: %v", err)
	}
	if stopped := server.status(); stopped.Running || stopped.Endpoint != "" {
		t.Fatalf("MCP server did not stop cleanly: %+v", stopped)
	}
}
