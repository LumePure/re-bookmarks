package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

var ErrUnsafeURL = errors.New("unsafe URL")

type IPResolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

type URLPolicy struct {
	resolver IPResolver
}

func NewURLPolicy(resolver IPResolver) *URLPolicy {
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	return &URLPolicy{resolver: resolver}
}

func (p *URLPolicy) Validate(ctx context.Context, rawURL string) error {
	target, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("%w: invalid URL", ErrUnsafeURL)
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return fmt.Errorf("%w: unsupported scheme", ErrUnsafeURL)
	}
	if target.User != nil {
		return fmt.Errorf("%w: embedded credentials", ErrUnsafeURL)
	}

	host := strings.TrimSuffix(strings.ToLower(target.Hostname()), ".")
	if host == "" {
		return fmt.Errorf("%w: missing host", ErrUnsafeURL)
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return fmt.Errorf("%w: local hostname", ErrUnsafeURL)
	}

	_, err = p.publicAddresses(ctx, host)
	return err
}

func (p *URLPolicy) publicAddresses(ctx context.Context, host string) ([]net.IP, error) {
	if literal := net.ParseIP(host); literal != nil {
		if !isPublicIP(literal) {
			return nil, fmt.Errorf("%w: non-public IP", ErrUnsafeURL)
		}
		return []net.IP{literal}, nil
	}

	addresses, err := p.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve target host: %w", err)
	}
	if len(addresses) == 0 {
		return nil, fmt.Errorf("resolve target host: no addresses")
	}
	public := make([]net.IP, 0, len(addresses))
	for _, address := range addresses {
		if !isPublicIP(address.IP) {
			return nil, fmt.Errorf("%w: host resolves to non-public IP", ErrUnsafeURL)
		}
		public = append(public, address.IP)
	}
	return public, nil
}

func isPublicIP(ip net.IP) bool {
	return ip != nil &&
		ip.IsGlobalUnicast() &&
		!ip.IsPrivate() &&
		!ip.IsLoopback() &&
		!ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() &&
		!ip.IsMulticast() &&
		!ip.IsUnspecified()
}
