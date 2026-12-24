package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"collect/internal/model"
	"collect/internal/store"
)

func seedCatalog(t *testing.T) *Catalog {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	body := strings.Repeat("padding ", 200) + "needleword appears only deep in the extracted article"
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Upsert([]model.Item{
		{
			Source: model.SourceRSS, ExternalID: "deep", Kind: model.KindArticle,
			Title: "Long article", Body: body, URL: "https://example.com/deep",
			Tags: []string{"go"}, SavedAt: base, SyncedAt: base,
		},
		{
			Source: model.SourceTelegram, ExternalID: "fresh", Kind: model.KindText,
			Title: "Fresh note", Body: "a short note about needleword",
			SavedAt: base.Add(time.Minute), SyncedAt: base,
		},
	})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return NewCatalog(dir)
}

func TestServerLatestStatelessProtocol(t *testing.T) {
	cat := seedCatalog(t)
	server := NewServer(cat, "test")
	serverConn, clientConn := net.Pipe()
	defer serverConn.Close()
	defer clientConn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ss, err := server.Connect(ctx, &mcp.IOTransport{Reader: serverConn, Writer: serverConn}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()

	reader := bufio.NewReader(clientConn)
	discover := `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"raw-client","version":"1"}}}}`
	resp := sendRaw(t, clientConn, reader, discover)
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("discover response = %v, want result", resp)
	}
	versions, ok := result["supportedVersions"].([]any)
	if !ok || len(versions) != 1 || versions[0] != ProtocolVersion {
		t.Fatalf("supportedVersions = %v, want only %s", result["supportedVersions"], ProtocolVersion)
	}
	caps, _ := result["capabilities"].(map[string]any)
	if _, ok := caps["tools"]; !ok {
		t.Fatalf("capabilities = %v, want tools", result["capabilities"])
	}

	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"raw-client","version":"1"}},"name":"search_items","arguments":{"query":"needleword"}}}`
	resp = sendRaw(t, clientConn, reader, call)
	result, ok = resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("tools/call response = %v, want result", resp)
	}
	if isErr, _ := result["isError"].(bool); isErr {
		t.Fatalf("tools/call result = %v, want success", result)
	}
	structured, _ := result["structuredContent"].(map[string]any)
	if structured["total"] != float64(2) {
		t.Fatalf("structuredContent = %v, want total 2", structured)
	}
}

func TestServerToolsWithSDKClient(t *testing.T) {
	cat := seedCatalog(t)
	server := NewServer(cat, "test")
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ss, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, clientTransport, &mcp.ClientSessionOptions{ProtocolVersion: ProtocolVersion})
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	init := cs.InitializeResult()
	if init == nil || init.ProtocolVersion != ProtocolVersion {
		t.Fatalf("negotiated init = %+v, want %s", init, ProtocolVersion)
	}
	disc, err := cs.Discover(ctx, &mcp.DiscoverParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(disc.SupportedVersions) != 1 || disc.SupportedVersions[0] != ProtocolVersion {
		t.Fatalf("discover versions = %v, want [%s]", disc.SupportedVersions, ProtocolVersion)
	}

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("tool %s missing readOnly annotation", tool.Name)
		}
	}
	if !names["search_items"] || !names["get_item"] || len(names) != 2 {
		t.Fatalf("tools = %v, want search_items and get_item", names)
	}

	search := callTool[SearchResult](t, cs, "search_items", map[string]any{"query": "needleword"})
	if search.Total != 2 || search.Count != 2 {
		t.Fatalf("search = %+v, want 2 matches", search)
	}
	for _, it := range search.Items {
		if !strings.Contains(it.Excerpt, "needleword") {
			t.Fatalf("excerpt = %q, want needleword", it.Excerpt)
		}
	}
	page := callTool[SearchResult](t, cs, "search_items", map[string]any{"limit": 1})
	if page.Total != 2 || page.Count != 1 || !page.HasMore {
		t.Fatalf("page = %+v", page)
	}

	item := callTool[GetItemResult](t, cs, "get_item", map[string]any{"key": "rss:deep", "max_chars": 10})
	if item.Body != "padding pa" || !item.Truncated || item.BodyChars <= 10 {
		t.Fatalf("get_item window = %+v", item)
	}
	full := callTool[GetItemResult](t, cs, "get_item", map[string]any{"key": "rss:deep"})
	if full.Truncated || !strings.Contains(full.Body, "needleword") || len(full.Tags) != 1 || full.Tags[0] != "go" {
		t.Fatalf("get_item full = %+v", full)
	}

	invalid := callRawTool(t, cs, "search_items", map[string]any{"source": "x"})
	if !invalid.IsError || !textContains(invalid, "unknown source") {
		t.Fatalf("invalid source result = %+v", invalid)
	}
	missing := callRawTool(t, cs, "get_item", map[string]any{"key": "rss:missing"})
	if !missing.IsError || !textContains(missing, "not found") {
		t.Fatalf("missing item result = %+v", missing)
	}
}

func sendRaw(t *testing.T, conn net.Conn, reader *bufio.Reader, request string) map[string]any {
	t.Helper()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, request+"\n"); err != nil {
		t.Fatal(err)
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		t.Fatalf("unmarshal response %q: %v", line, err)
	}
	return resp
}

func callTool[T any](t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) T {
	t.Helper()
	res := callRawTool(t, cs, name, args)
	if res.IsError {
		t.Fatalf("%s returned error: %s", name, toolText(res))
	}
	var out T
	if err := json.Unmarshal([]byte(toolText(res)), &out); err != nil {
		t.Fatalf("unmarshal %s result: %v", name, err)
	}
	return out
}

func callRawTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s): %v", name, err)
	}
	return res
}

func toolText(res *mcp.CallToolResult) string {
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	return ""
}

func textContains(res *mcp.CallToolResult, want string) bool {
	return strings.Contains(toolText(res), want)
}
