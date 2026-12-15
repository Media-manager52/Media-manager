package newznab

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/releases"
)

func rejectAutomaticRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

type requestOrigin struct {
	scheme   string
	hostname string
	port     string
}

func exactOrigin(target *url.URL) (requestOrigin, error) {
	if target == nil || target.User != nil || target.Fragment != "" || strings.TrimSpace(target.Host) == "" {
		return requestOrigin{}, ErrUnsafeRedirect
	}
	scheme := strings.ToLower(strings.TrimSpace(target.Scheme))
	if scheme != "http" && scheme != "https" {
		return requestOrigin{}, ErrUnsafeRedirect
	}
	hostname, err := normalizeHostname(target.Hostname())
	if err != nil {
		return requestOrigin{}, err
	}
	port := target.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	portNumber, err := strconv.ParseUint(port, 10, 16)
	if err != nil || portNumber == 0 {
		return requestOrigin{}, ErrUnsafeRedirect
	}
	return requestOrigin{scheme: scheme, hostname: hostname, port: strconv.FormatUint(portNumber, 10)}, nil
}

func normalizeHostname(hostname string) (string, error) {
	hostname = strings.TrimRight(strings.ToLower(strings.TrimSpace(hostname)), ".")
	if hostname == "" {
		return "", ErrUnsafeRedirect
	}
	for _, character := range hostname {
		if character <= 0x20 || character >= 0x7f {
			return "", ErrUnsafeRedirect
		}
	}
	return hostname, nil
}

func newNewznabRequest(ctx context.Context, target *url.URL) (*http.Request, error) {
	if target == nil {
		return nil, ErrUnsafeRedirect
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/xml, application/rss+xml, text/plain;q=0.8")
	request.Header.Set("User-Agent", "MediaManager/1")
	request.Header.Del("Referer")
	return request, nil
}

func isRedirectStatus(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

func (client *Client) doWithManualRedirects(ctx context.Context, initial *http.Request, allowCrossOrigin bool, guard func(context.Context) error) (*http.Response, func(), bool, error) {
	if initial == nil || initial.URL == nil {
		return nil, func() {}, false, ErrUnsafeRedirect
	}
	originalOrigin, err := exactOrigin(initial.URL)
	if err != nil {
		return nil, func() {}, false, ErrUnsafeRedirect
	}
	request := initial
	for redirectCount := 0; ; redirectCount++ {
		currentOrigin, originErr := exactOrigin(request.URL)
		if originErr != nil {
			return nil, func() {}, redirectCount > 0, ErrUnsafeRedirect
		}
		requestClient := client.http
		closeTransport := func() {}
		if currentOrigin != originalOrigin {
			if !allowCrossOrigin {
				return nil, func() {}, redirectCount > 0, ErrCrossHostRedirect
			}
			addresses, resolveErr := client.resolveAndValidateRedirectTarget(ctx, request.URL)
			if resolveErr != nil {
				return nil, func() {}, redirectCount > 0, resolveErr
			}
			transport, transportErr := client.newPinnedRedirectTransport(request.URL, addresses)
			if transportErr != nil {
				return nil, func() {}, redirectCount > 0, transportErr
			}
			requestClient = &http.Client{Transport: transport, CheckRedirect: rejectAutomaticRedirect}
			closeTransport = transport.CloseIdleConnections
		}
		if guard != nil {
			if guardErr := guard(ctx); guardErr != nil {
				closeTransport()
				return nil, func() {}, redirectCount > 0, guardErr
			}
		}
		response, requestErr := requestClient.Do(request)
		if requestErr != nil {
			closeTransport()
			return nil, func() {}, redirectCount > 0, requestErr
		}
		if !isRedirectStatus(response.StatusCode) {
			return response, closeTransport, redirectCount > 0, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, redirectDrainLimit))
		_ = response.Body.Close()
		closeTransport()
		if redirectCount >= maxRedirects {
			return nil, func() {}, true, ErrTooManyRedirects
		}
		next, redirectErr := client.redirectTarget(request.URL, response)
		if redirectErr != nil {
			return nil, func() {}, true, redirectErr
		}
		request, redirectErr = newNewznabRequest(ctx, next)
		if redirectErr != nil {
			return nil, func() {}, true, ErrUnsafeRedirect
		}
	}
}

func (client *Client) redirectTarget(previous *url.URL, response *http.Response) (*url.URL, error) {
	if previous == nil || response == nil {
		return nil, unsafeRedirect(ErrRedirectURLPolicy)
	}
	location := response.Header.Get("Location")
	if strings.TrimSpace(location) == "" || len(location) > 8192 {
		return nil, unsafeRedirect(ErrRedirectURLPolicy)
	}
	reference, err := url.Parse(location)
	if err != nil || reference.User != nil || reference.Fragment != "" {
		return nil, unsafeRedirect(ErrRedirectURLPolicy)
	}
	target := previous.ResolveReference(reference)
	if reference.RawQuery == "" && !reference.ForceQuery {
		target.RawQuery = ""
		target.ForceQuery = false
	}
	if target.User != nil || target.Fragment != "" || len(target.String()) > 8192 {
		return nil, unsafeRedirect(ErrRedirectURLPolicy)
	}
	if err := stripRedirectSourceCredential(target, client.config.APIKey); err != nil {
		return nil, unsafeRedirect(ErrRedirectURLPolicy)
	}
	previousOrigin, err := exactOrigin(previous)
	if err != nil {
		return nil, unsafeRedirect(ErrRedirectURLPolicy)
	}
	targetOrigin, err := exactOrigin(target)
	if err != nil {
		return nil, unsafeRedirect(ErrRedirectURLPolicy)
	}
	if targetOrigin != previousOrigin && releases.ContainsEncodedCredential(target.String(), client.config.APIKey) {
		return nil, unsafeRedirect(ErrRedirectURLPolicy)
	}
	if targetOrigin != previousOrigin && targetOrigin.scheme == "http" && previousOrigin.scheme == "https" {
		return nil, ErrTLSDowngrade
	}
	return target, nil
}

func stripRedirectSourceCredential(target *url.URL, secret string) error {
	if target == nil || target.RawQuery == "" || secret == "" {
		return nil
	}
	components := strings.Split(target.RawQuery, "&")
	retained := make([]string, 0, len(components))
	for _, component := range components {
		name, value, _ := strings.Cut(component, "=")
		decodedName, nameErr := url.QueryUnescape(name)
		decodedValue, valueErr := url.QueryUnescape(value)
		if nameErr != nil || valueErr != nil {
			return ErrRedirectURLPolicy
		}
		if strings.Contains(component, secret) || strings.Contains(decodedName, secret) || strings.Contains(decodedValue, secret) {
			continue
		}
		retained = append(retained, component)
	}
	target.RawQuery = strings.Join(retained, "&")
	if target.RawQuery == "" {
		target.ForceQuery = false
	}
	return nil
}

func (client *Client) resolveAndValidateRedirectTarget(ctx context.Context, target *url.URL) ([]netip.Addr, error) {
	origin, err := exactOrigin(target)
	if err != nil || target == nil || len(target.String()) > 8192 || origin.scheme != "https" || origin.port != "443" || origin.hostname == "localhost" || net.ParseIP(origin.hostname) != nil || client.resolveRedirectAddresses == nil {
		return nil, unsafeRedirect(ErrRedirectURLPolicy)
	}
	addresses, err := client.resolveRedirectAddresses(ctx, origin.hostname)
	if err != nil {
		return nil, unsafeRedirect(ErrRedirectDNS)
	}
	if len(addresses) == 0 || len(addresses) > maxRedirectAddresses {
		return nil, unsafeRedirect(ErrRedirectAddress)
	}
	validated := make([]netip.Addr, 0, len(addresses))
	seen := make(map[netip.Addr]struct{}, len(addresses))
	for _, address := range addresses {
		address = address.Unmap()
		if !publicInternetAddress(address) {
			return nil, unsafeRedirect(ErrRedirectAddress)
		}
		if _, exists := seen[address]; exists {
			continue
		}
		seen[address] = struct{}{}
		validated = append(validated, address)
	}
	if len(validated) == 0 {
		return nil, unsafeRedirect(ErrRedirectAddress)
	}
	return validated, nil
}

func lookupRedirectAddresses(ctx context.Context, hostname string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", hostname)
}

func defaultPinnedDialer(timeout time.Duration) func(context.Context, string, string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: timeout}
	return dialer.DialContext
}

func (client *Client) newPinnedRedirectTransport(target *url.URL, addresses []netip.Addr) (*http.Transport, error) {
	origin, err := exactOrigin(target)
	if err != nil || origin.scheme != "https" || origin.port != "443" || len(addresses) == 0 || client.dialPinnedAddress == nil {
		return nil, unsafeRedirect(ErrRedirectTransport)
	}
	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: origin.hostname,
		NextProtos: []string{"http/1.1"},
	}
	if base, ok := client.transport.(*http.Transport); ok && base.TLSClientConfig != nil {
		if base.TLSClientConfig.InsecureSkipVerify {
			return nil, unsafeRedirect(ErrRedirectTransport)
		}
		tlsConfig.RootCAs = base.TLSClientConfig.RootCAs
		if base.TLSClientConfig.MinVersion > tlsConfig.MinVersion {
			tlsConfig.MinVersion = base.TLSClientConfig.MinVersion
		}
	}
	dialPinned := client.dialPinnedAddress
	transport := &http.Transport{
		Proxy:                  nil,
		DisableKeepAlives:      true,
		MaxIdleConns:           0,
		MaxIdleConnsPerHost:    -1,
		MaxConnsPerHost:        1,
		IdleConnTimeout:        0,
		TLSClientConfig:        tlsConfig,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  client.config.Timeout,
		ExpectContinueTimeout:  time.Second,
		MaxResponseHeaderBytes: 1 << 20,
		ForceAttemptHTTP2:      false,
	}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		hostname, port, splitErr := net.SplitHostPort(address)
		if splitErr != nil || port != origin.port {
			return nil, unsafeRedirect(ErrRedirectTransport)
		}
		normalized, normalizeErr := normalizeHostname(hostname)
		if normalizeErr != nil || normalized != origin.hostname {
			return nil, unsafeRedirect(ErrRedirectTransport)
		}
		var lastErr error
		for _, validatedAddress := range addresses {
			connection, dialErr := dialPinned(ctx, network, net.JoinHostPort(validatedAddress.String(), origin.port))
			if dialErr == nil {
				return connection, nil
			}
			lastErr = dialErr
			if ctx.Err() != nil {
				break
			}
		}
		if lastErr == nil {
			lastErr = unsafeRedirect(ErrRedirectTransport)
		}
		return nil, lastErr
	}
	return transport, nil
}

var nonPublicInternetPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
}

func publicInternetAddress(address netip.Addr) bool {
	if !address.IsValid() || !address.IsGlobalUnicast() || address.IsPrivate() || address.IsLoopback() || address.IsLinkLocalUnicast() || address.IsUnspecified() {
		return false
	}
	for _, prefix := range nonPublicInternetPrefixes {
		if prefix.Contains(address) {
			return false
		}
	}
	return true
}
