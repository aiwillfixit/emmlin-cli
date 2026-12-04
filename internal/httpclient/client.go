package httpclient

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ValidateServerURL enforces HTTPS for all remote servers while allowing plain HTTP
// exclusively for loopback addresses (localhost, 127.0.0.1, ::1) used in local development.
func ValidateServerURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", fmt.Errorf("server_url is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid server_url: %w", err)
	}
	if u.User != nil {
		return "", fmt.Errorf("server_url must not contain embedded credentials")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("server_url must include a hostname")
	}

	switch strings.ToLower(u.Scheme) {
	case "https":
		return trimmed, nil
	case "http":
		if isLoopbackHost(host) {
			return trimmed, nil
		}
		return "", fmt.Errorf("insecure http:// server_url %q refused; use https:// (http:// is allowed only for localhost/127.0.0.1)", trimmed)
	default:
		return "", fmt.Errorf("unsupported server_url scheme %q (use https://)", u.Scheme)
	}
}

func isLoopbackHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// New returns a hardened HTTP client enforcing TLS 1.2+, explicit timeouts,
// and refusing HTTP redirects so Authorization headers can never leak cross-origin.
func New(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{
		MinVersion: tls.VersionTLS12,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// NewStream returns a hardened HTTP client for long-lived unidirectional SSE streams:
// TLS 1.2+, redirects disabled, bounded header handshake, and no total request timeout.
func NewStream() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{
		MinVersion: tls.VersionTLS12,
	}
	transport.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{
		Timeout:   0,
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
