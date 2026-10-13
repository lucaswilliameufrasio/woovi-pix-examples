package main

import (
	"net/http"
	"testing"
	"time"
)

func TestLocalHTTPServerBoundsConnectionsAndHeaders(t *testing.T) {
	server := localHTTPServer(http.NotFoundHandler())
	if server.ReadHeaderTimeout != 5*time.Second ||
		server.ReadTimeout != 10*time.Second ||
		server.WriteTimeout != 15*time.Second ||
		server.IdleTimeout != 60*time.Second ||
		server.MaxHeaderBytes != 16*1024 {
		t.Fatal("local HTTP server must enforce bounded timeouts and header size")
	}
}

func TestLoopbackAddress(t *testing.T) {
	tests := []struct {
		address string
		valid   bool
	}{{"127.0.0.1:8080", true}, {"[::1]:8080", true}, {"0.0.0.0:8080", false}, {":8080", false}, {"example.com:8080", false}, {"127.0.0.1", false}}
	for _, tt := range tests {
		t.Run(tt.address, func(t *testing.T) {
			if got := loopbackAddress(tt.address); got != tt.valid {
				t.Fatalf("loopbackAddress(%q)=%v want %v", tt.address, got, tt.valid)
			}
		})
	}
}
