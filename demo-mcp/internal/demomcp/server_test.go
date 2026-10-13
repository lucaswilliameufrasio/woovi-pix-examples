package demomcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testOperatorToken = "test-only-operator-token-0123456789abcdef"

func TestNewRequiresOneDemoLoopbackOriginAndOperatorToken(t *testing.T) {
	tests := []struct {
		name   string
		config Config
	}{
		{name: "unknown demo", config: Config{Demo: "all", APIBaseURL: "http://127.0.0.1:8080", OperatorToken: testOperatorToken}},
		{name: "missing token", config: Config{Demo: Offers, APIBaseURL: "http://127.0.0.1:8080"}},
		{name: "short token", config: Config{Demo: Offers, APIBaseURL: "http://127.0.0.1:8080", OperatorToken: "short"}},
		{name: "header control token", config: Config{Demo: Offers, APIBaseURL: "http://127.0.0.1:8080", OperatorToken: "token-with-control-0123456789\r\n"}},
		{name: "oversized token", config: Config{Demo: Offers, APIBaseURL: "http://127.0.0.1:8080", OperatorToken: strings.Repeat("x", 513)}},
		{name: "remote host", config: Config{Demo: Offers, APIBaseURL: "http://example.com:8080", OperatorToken: testOperatorToken}},
		{name: "https host", config: Config{Demo: Offers, APIBaseURL: "https://127.0.0.1:8080", OperatorToken: testOperatorToken}},
		{name: "URL credentials", config: Config{Demo: Offers, APIBaseURL: "http://user:pass@127.0.0.1:8080", OperatorToken: testOperatorToken}},
		{name: "URL path", config: Config{Demo: Offers, APIBaseURL: "http://127.0.0.1:8080/v1", OperatorToken: testOperatorToken}},
		{name: "URL query", config: Config{Demo: Offers, APIBaseURL: "http://127.0.0.1:8080?token=secret", OperatorToken: testOperatorToken}},
		{name: "invalid port", config: Config{Demo: Offers, APIBaseURL: "http://127.0.0.1:bad", OperatorToken: testOperatorToken}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := New(test.config)
			if err == nil {
				t.Fatal("expected invalid local MCP configuration to be rejected")
			}
			if test.config.OperatorToken != "" && strings.Contains(err.Error(), test.config.OperatorToken) {
				t.Fatal("configuration error included the operator token")
			}
		})
	}

	for _, address := range []string{"127.0.0.1", "::1"} {
		host := address
		if strings.Contains(address, ":") {
			host = "[" + address + "]"
		}
		if _, err := parseLoopbackURL("http://" + host + ":8080"); err != nil {
			t.Fatalf("valid loopback address %q rejected: %v", address, err)
		}
	}
}

func TestEachDemoExposesOnlyReadOnlyToolsAndCallsFixedLocalRoutes(t *testing.T) {
	tests := []struct {
		name       string
		demo       Demo
		toolNames  []string
		arguments  map[string]any
		wantPath   string
		wantHeader string
	}{
		{name: "offers catalog", demo: Offers, toolNames: []string{"offers_list_catalog", "offers_get_order", "offers_get_local_checkout"}, arguments: map[string]any{}, wantPath: "/v1/offers"},
		{name: "offers order", demo: Offers, toolNames: []string{"offers_list_catalog", "offers_get_order", "offers_get_local_checkout"}, arguments: map[string]any{"order_id": "order_123"}, wantPath: "/v1/operator/orders/order_123", wantHeader: "Bearer " + testOperatorToken},
		{name: "offers checkout", demo: Offers, toolNames: []string{"offers_list_catalog", "offers_get_order", "offers_get_local_checkout"}, arguments: map[string]any{"order_id": "order_123"}, wantPath: "/v1/operator/orders/order_123/checkout", wantHeader: "Bearer " + testOperatorToken},
		{name: "click products", demo: ClickCollect, toolNames: []string{"click_collect_list_products", "click_collect_list_store_orders"}, arguments: map[string]any{}, wantPath: "/v1/products"},
		{name: "click operator queue", demo: ClickCollect, toolNames: []string{"click_collect_list_products", "click_collect_list_store_orders"}, arguments: map[string]any{}, wantPath: "/v1/operator/orders", wantHeader: testOperatorToken},
		{name: "reservation availability", demo: Reservations, toolNames: []string{"reservations_get_availability", "reservations_list_operator_reservations"}, arguments: map[string]any{"date": "2026-10-12"}, wantPath: "/v1/availability?date=2026-10-12"},
		{name: "reservation operator list", demo: Reservations, toolNames: []string{"reservations_get_availability", "reservations_list_operator_reservations"}, arguments: map[string]any{}, wantPath: "/v1/operator/reservations", wantHeader: "Bearer " + testOperatorToken},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requestCount := 0
			fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requestCount++
				if r.Method != http.MethodGet {
					t.Errorf("MCP attempted non-read method %q", r.Method)
				}
				if r.URL.RequestURI() != test.wantPath {
					t.Errorf("unexpected fixed route %q", r.URL.RequestURI())
				}
				if test.wantHeader != "" {
					name, value := "Authorization", test.wantHeader
					if test.demo == ClickCollect {
						name = "X-Demo-Token"
					}
					if r.Header.Get(name) != value {
						t.Errorf("operator credential was not sent using %s", name)
					}
				} else if r.Header.Get("Authorization") != "" || r.Header.Get("X-Demo-Token") != "" {
					t.Error("public read route unexpectedly received operator credentials")
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				if test.wantPath == "/v1/offers" || test.wantPath == "/v1/products" || test.wantPath == "/v1/operator/orders" || test.wantPath == "/v1/operator/reservations" {
					_, _ = w.Write([]byte(`[{"id":"fixture"}]`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"fixture"}`))
			}))
			defer fixture.Close()

			server, err := New(Config{Demo: test.demo, APIBaseURL: fixture.URL, OperatorToken: testOperatorToken})
			if err != nil {
				t.Fatal(err)
			}
			session := connect(t, server)
			listed, err := session.ListTools(context.Background(), &mcp.ListToolsParams{})
			if err != nil {
				t.Fatal(err)
			}
			if len(listed.Tools) != len(test.toolNames) {
				t.Fatalf("got %d tools, want %d", len(listed.Tools), len(test.toolNames))
			}
			for _, tool := range listed.Tools {
				if !contains(test.toolNames, tool.Name) {
					t.Errorf("unexpected tool %q for selected demo", tool.Name)
				}
				if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
					t.Errorf("tool %q is missing its read-only annotation", tool.Name)
				}
			}
			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: toolForPath(test.wantPath), Arguments: test.arguments})
			if err != nil {
				t.Fatal(err)
			}
			if result.IsError {
				t.Fatalf("read-only tool returned an error: %#v", result.Content)
			}
			if result.StructuredContent == nil {
				t.Fatal("tool result did not include structured content")
			}
			if requestCount != 1 {
				t.Fatalf("got %d API requests, want exactly one", requestCount)
			}
		})
	}
}

func TestMCPErrorsDoNotExposeBackendBodiesOrCredentials(t *testing.T) {
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"` + testOperatorToken + `","error_code":"OPERATOR_UNAUTHORIZED"}`))
	}))
	defer fixture.Close()

	server, err := New(Config{Demo: Offers, APIBaseURL: fixture.URL, OperatorToken: testOperatorToken})
	if err != nil {
		t.Fatal(err)
	}
	result, err := connect(t, server).CallTool(context.Background(), &mcp.CallToolParams{Name: "offers_get_order", Arguments: map[string]any{"order_id": "order_123"}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Fatal("unauthorized backend response must be a tool error")
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), testOperatorToken) || strings.Contains(string(encoded), "OPERATOR_UNAUTHORIZED") {
		t.Fatal("MCP error output leaked backend body or operator credential")
	}
}

func TestMCPClientDoesNotFollowRedirectsToOtherHosts(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer target.Close()

	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusFound)
	}))
	defer source.Close()

	server, err := New(Config{Demo: Offers, APIBaseURL: source.URL, OperatorToken: testOperatorToken})
	if err != nil {
		t.Fatal(err)
	}
	result, err := connect(t, server).CallTool(context.Background(), &mcp.CallToolParams{Name: "offers_list_catalog", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Fatal("redirect response should fail instead of being followed")
	}
	if redirected.Load() != 0 {
		t.Fatal("local API redirect was followed to another server")
	}
}

func TestMCPRejectsInvalidIdentifiersAndInvalidAvailabilityDatesBeforeHTTP(t *testing.T) {
	requestCount := 0
	fixture := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requestCount++
	}))
	defer fixture.Close()

	tests := []struct {
		name string
		tool string
		args map[string]any
		demo Demo
	}{
		{name: "path traversal order", tool: "offers_get_order", args: map[string]any{"order_id": "../secret"}, demo: Offers},
		{name: "impossible date", tool: "reservations_get_availability", args: map[string]any{"date": "2026-99-99"}, demo: Reservations},
		{name: "noncanonical date", tool: "reservations_get_availability", args: map[string]any{"date": "2026-1-2"}, demo: Reservations},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server, err := New(Config{Demo: test.demo, APIBaseURL: fixture.URL, OperatorToken: testOperatorToken})
			if err != nil {
				t.Fatal(err)
			}
			result, err := connect(t, server).CallTool(context.Background(), &mcp.CallToolParams{Name: test.tool, Arguments: test.args})
			if err != nil {
				t.Fatal(err)
			}
			if !result.IsError {
				t.Fatal("invalid tool arguments should return an error")
			}
		})
	}
	if requestCount != 0 {
		t.Fatalf("invalid arguments made %d HTTP requests", requestCount)
	}
}

func TestLocalAPIRequestDeadlineReturnsGenericTimeout(t *testing.T) {
	started := make(chan struct{})
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer fixture.Close()

	baseURL, err := parseLoopbackURL(fixture.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &apiClient{
		baseURL: *baseURL,
		token:   testOperatorToken,
		transport: &http.Client{
			Timeout:   requestTimeout,
			Transport: &http.Transport{Proxy: nil},
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, _, err = client.get(ctx, "/v1/offers", authNone, rootArray)
	if err == nil || err.Error() != "local demo API timed out" {
		t.Fatalf("got timeout error %v, want a sanitized timeout", err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("fixture did not receive the request")
	}
}

func TestExecutableServesReadOnlyToolsOverStdio(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "demo-mcp")
	build := exec.Command("go", "build", "-o", binary, "../../cmd/demo-mcp")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build stdio MCP executable: %v\n%s", err, output)
	}
	tests := []struct {
		name       string
		demo       string
		tool       string
		arguments  map[string]any
		path       string
		header     string
		headerName string
		body       string
	}{
		{
			name:       "offers",
			demo:       "offers",
			tool:       "offers_get_order",
			arguments:  map[string]any{"order_id": "order_123"},
			path:       "/v1/operator/orders/order_123",
			header:     "Bearer " + testOperatorToken,
			headerName: "Authorization",
			body:       `{"id":"order_123","state":"pending_payment"}`,
		},
		{
			name:       "click-collect",
			demo:       "click-collect",
			tool:       "click_collect_list_store_orders",
			arguments:  map[string]any{},
			path:       "/v1/operator/orders",
			header:     testOperatorToken,
			headerName: "X-Demo-Token",
			body:       `[{"id":"order_123"}]`,
		},
		{
			name:       "reservations",
			demo:       "reservations",
			tool:       "reservations_list_operator_reservations",
			arguments:  map[string]any{},
			path:       "/v1/operator/reservations",
			header:     "Bearer " + testOperatorToken,
			headerName: "Authorization",
			body:       `[{"id":"reservation_123"}]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var requestCount atomic.Int32
			fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requestCount.Add(1)
				if r.Method != http.MethodGet || r.URL.RequestURI() != test.path {
					t.Errorf("unexpected stdio tool request %s %s", r.Method, r.URL.RequestURI())
				}
				if r.Header.Get(test.headerName) != test.header {
					t.Errorf("unexpected operator credential header %s", test.headerName)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(test.body))
			}))
			t.Cleanup(fixture.Close)

			command := exec.Command(binary)
			command.Env = []string{
				"PATH=" + os.Getenv("PATH"),
				"HOME=" + os.Getenv("HOME"),
				"DEMO_NAME=" + test.demo,
				"DEMO_API_BASE_URL=" + fixture.URL,
				"DEMO_OPERATOR_TOKEN=" + testOperatorToken,
			}
			client := mcp.NewClient(&mcp.Implementation{Name: "demo-mcp-test", Version: "1.0.0"}, nil)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			t.Cleanup(cancel)
			session, err := client.Connect(ctx, &mcp.CommandTransport{Command: command}, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = session.Close() })
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: test.tool, Arguments: test.arguments})
			if err != nil {
				t.Fatal(err)
			}
			if result.IsError || result.StructuredContent == nil {
				t.Fatalf("stdio process did not return a successful structured read: %#v", result)
			}
			if requestCount.Load() != 1 {
				t.Fatalf("stdio process made %d API requests, want exactly one", requestCount.Load())
			}
		})
	}
}

func connect(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "demo-mcp-test", Version: "1.0.0"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })
	return clientSession
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func toolForPath(path string) string {
	switch path {
	case "/v1/offers":
		return "offers_list_catalog"
	case "/v1/operator/orders/order_123":
		return "offers_get_order"
	case "/v1/operator/orders/order_123/checkout":
		return "offers_get_local_checkout"
	case "/v1/products":
		return "click_collect_list_products"
	case "/v1/operator/orders":
		return "click_collect_list_store_orders"
	case "/v1/availability?date=2026-10-12":
		return "reservations_get_availability"
	case "/v1/operator/reservations":
		return "reservations_list_operator_reservations"
	default:
		return ""
	}
}
