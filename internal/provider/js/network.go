package js

import (
	"github.com/SeltikHD/AniLoom/internal/provider"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

const limit = 256 << 10

func allowedURL(raw string, origins []string) (*url.URL, error) {
	return checkedURL(raw, origins, false)
}

func checkedURL(raw string, origins []string, allowHTTP bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || (u.Scheme != "https" && !(allowHTTP && u.Scheme == "http")) || u.User != nil || u.Opaque != "" ||
		u.Hostname() == "" || !slices.Contains(origins, u.Scheme+"://"+u.Host) {
		return nil, errors.New("HTTPS origin is not approved")
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !publicIP(ip) {
		return nil, errors.New("destination is a non-public address")
	}
	return u, nil
}

var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

var globalV6 = netip.MustParsePrefix("2000::/3")

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.Zone() == "" && ip.IsGlobalUnicast() && !ip.IsPrivate() &&
		(ip.Is4() || globalV6.Contains(ip)) &&
		!slices.ContainsFunc(nonPublic, func(p netip.Prefix) bool { return p.Contains(ip) })
}

func publicAddresses(ctx context.Context, host string) ([]netip.Addr, error) {
	if !strings.Contains(host, ".") && !strings.Contains(host, ":") {
		return nil, errors.New("destination must use a fully qualified host")
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !publicIP(ip) {
			return nil, errors.New("destination is a non-public address")
		}
		return []netip.Addr{ip}, nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", strings.TrimSuffix(host, ".")+".")
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 || slices.ContainsFunc(ips, func(ip netip.Addr) bool { return !publicIP(ip) }) {
		return nil, errors.New("destination resolves to a non-public address")
	}
	return ips, nil
}

func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := publicAddresses(ctx, host)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 2 * time.Second}
	for _, ip := range ips {
		// Dial the checked address directly. TLS still authenticates the URL host.
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("could not connect to approved destination")
}

func redirectPolicy(origins []string) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		req.Header.Del("Referer")
		if len(via) > 3 {
			return errors.New("redirect limit reached")
		}
		_, err := allowedURL(req.URL.String(), origins)
		return err
	}
}

func fetch(ctx context.Context, client *http.Client, raw string, origins []string) (string, error) {
	u, err := allowedURL(raw, origins)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if len(data) > limit {
		return "", errors.New("HTTP response exceeds 256 KiB")
	}
	return string(data), err
}

func fetchBroker(ctx context.Context, manifest provider.Manifest) func(string) (string, error) {
	transport := &http.Transport{DialContext: dialPublic, MaxResponseHeaderBytes: 32 << 10, DisableKeepAlives: true}
	client := &http.Client{Transport: transport, CheckRedirect: redirectPolicy(manifest.NetworkOrigins)}
	return func(raw string) (string, error) {
		if !slices.Contains(manifest.Permissions, "network") || len(raw) > 4096 {
			return "", errors.New("network permission denied")
		}
		body, err := fetch(ctx, client, raw, manifest.NetworkOrigins)
		if err != nil {
			return "", errors.New("approved HTTP request rejected or unavailable")
		}
		return body, nil
	}
}

// RepositoryClient uses the same guarded dial and redirect policy as the SDK.
func RepositoryClient(origin string) *http.Client {
	return &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{
		DialContext: dialPublic, MaxResponseHeaderBytes: 32 << 10, DisableKeepAlives: true,
	}, CheckRedirect: redirectPolicy([]string{origin})}
}

// ValidatePlaybackTarget validates the URL and its explicitly approved origin.
func ValidatePlaybackTarget(raw string, origins []string, native bool) error {
	_, err := checkedURL(raw, origins, native)
	return err
}

func CheckApprovedBrowser(ctx context.Context, target string, origins []string) error {
	u, err := checkedURL(target, origins, false)
	if err != nil {
		return err
	}
	_, err = publicAddresses(ctx, u.Hostname())
	return err
}
