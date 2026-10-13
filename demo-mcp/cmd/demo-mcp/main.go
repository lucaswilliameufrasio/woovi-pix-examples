package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lucaseufrasio/woovi-pix-examples/demo-mcp/internal/demomcp"
)

func main() {
	logger := log.New(os.Stderr, "woovi-demo-mcp: ", log.LstdFlags)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	server, err := demomcp.New(demomcp.Config{
		Demo:          demomcp.Demo(strings.TrimSpace(os.Getenv("DEMO_NAME"))),
		APIBaseURL:    strings.TrimSpace(os.Getenv("DEMO_API_BASE_URL")),
		OperatorToken: os.Getenv("DEMO_OPERATOR_TOKEN"),
	})
	if err != nil {
		logger.Print("invalid local configuration")
		os.Exit(2)
	}
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
		logger.Print("MCP server stopped")
		os.Exit(1)
	}
}
