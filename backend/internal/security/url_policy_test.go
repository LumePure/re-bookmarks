package security

import (
	"context"
	"net"
	"testing"
)

type staticResolver map[string][]net.IPAddr

func (r staticResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	return r[host], nil
}

func TestURLPolicyAcceptsPublicHTTPSTarget(t *testing.T) {
	policy := NewURLPolicy(staticResolver{
		"example.com": {{IP: net.ParseIP("93.184.216.34")}},
	})

	if err := policy.Validate(context.Background(), "https://example.com/docs?q=1"); err != nil {
		t.Fatalf("Validate() error = %v, want nil", err)
	}
}

func TestURLPolicyRejectsUnsafeTargets(t *testing.T) {
	tests := []struct {
		name     string
		rawURL   string
		resolver staticResolver
	}{
		{name: "non http scheme", rawURL: "file:///etc/passwd"},
		{name: "embedded credentials", rawURL: "https://user:secret@example.com"},
		{name: "localhost name", rawURL: "http://localhost/admin"},
		{name: "local suffix", rawURL: "http://router.local/admin"},
		{name: "loopback literal", rawURL: "http://127.0.0.1/admin"},
		{name: "private resolved address", rawURL: "https://internal.example/admin", resolver: staticResolver{
			"internal.example": {{IP: net.ParseIP("10.10.0.8")}},
		}},
		{name: "link local resolved address", rawURL: "https://metadata.example/latest", resolver: staticResolver{
			"metadata.example": {{IP: net.ParseIP("169.254.169.254")}},
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			policy := NewURLPolicy(test.resolver)
			if err := policy.Validate(context.Background(), test.rawURL); err == nil {
				t.Fatalf("Validate(%q) error = nil, want rejection", test.rawURL)
			}
		})
	}
}
