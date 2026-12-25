package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPageURLAcceptsCanonicalAndExplicitService(t *testing.T) {
	for _, raw := range []string{defaultPage, "https://localhost:9443/components.html?theme=dark"} {
		got, err := pageURL(raw)
		if err != nil || got != raw {
			t.Fatalf("pageURL(%q) = %q, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"", "/live.html", "file:///old-demo.html", "javascript:alert(1)", "http:///components.html"} {
		if _, err := pageURL(raw); err == nil {
			t.Errorf("pageURL(%q) accepted a non-service address", raw)
		}
	}
}

func TestProbePageRequiresLiveComparisonService(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusNotFound, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			requests := make(chan string, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests <- r.Method + " " + r.URL.Path
				w.WriteHeader(status)
			}))
			page := server.URL + "/components.html"
			t.Cleanup(server.Close)
			err := probePage(context.Background(), page)
			select {
			case request := <-requests:
				if request != "GET /components.html" {
					t.Errorf("probe requested %q", request)
				}
			default:
				t.Fatalf("comparison endpoint was never requested: %v", err)
			}
			server.Close()
			if status == http.StatusOK && err != nil {
				t.Fatalf("live comparison rejected: %v", err)
			}
			if status != http.StatusOK && (err == nil || !strings.Contains(err.Error(), http.StatusText(status))) {
				t.Fatalf("HTTP %d did not produce an explicit service error: %v", status, err)
			}
			if err := probePage(context.Background(), page); err == nil || !strings.Contains(err.Error(), "比较服务不可用") {
				t.Fatalf("stopped service did not produce an unavailable error: %v", err)
			}
		})
	}
}
