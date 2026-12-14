package security

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestHTTPClientRejectsRedirectToPrivateTarget(t *testing.T) {
	policy := NewURLPolicy(staticResolver{})
	client := NewHTTPClient(policy, 5*time.Second)
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://127.0.0.1/admin", nil)
	if err != nil {
		t.Fatalf("NewRequestWithContext() error = %v", err)
	}

	if err := client.CheckRedirect(request, nil); err == nil {
		t.Fatal("CheckRedirect() error = nil, want private target rejection")
	}
}

func TestHTTPClientAllowsRedirectToPublicTarget(t *testing.T) {
	policy := NewURLPolicy(staticResolver{
		"example.com": {{IP: net.ParseIP("93.184.216.34")}},
	})
	client := NewHTTPClient(policy, 5*time.Second)
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://example.com/docs", nil)
	if err != nil {
		t.Fatalf("NewRequestWithContext() error = %v", err)
	}

	if err := client.CheckRedirect(request, nil); err != nil {
		t.Fatalf("CheckRedirect() error = %v, want nil", err)
	}
}
