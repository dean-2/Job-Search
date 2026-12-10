package discovery

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

const maxFeedBytes = 12 << 20

func publicURL(value string) (*url.URL, error) {
	parsed, err := url.Parse(value)
	if err != nil || !strings.HasPrefix(value, "https://") || parsed.User != nil || parsed.Hostname() == "" ||
		(parsed.Port() != "" && parsed.Port() != "443") || len(value) > 2048 || strings.ContainsAny(value, "\\\r\n\t ") {
		return nil, ErrInvalidURL
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if addr, err := netip.ParseAddr(host); err == nil && !publicAddress(addr) {
		return nil, ErrInvalidURL
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || !strings.Contains(host, ".") {
		return nil, ErrInvalidURL
	}
	return parsed, nil
}

var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

func publicAddress(address netip.Addr) bool {
	address = address.Unmap()
	return address.IsGlobalUnicast() && !address.IsPrivate() && !carrierNAT.Contains(address)
}

func publicDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(addresses) == 0 {
		return nil, errors.New("job source host did not resolve")
	}
	for _, addr := range addresses {
		if !publicAddress(addr) {
			return nil, ErrInvalidURL
		}
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	var last error
	for _, addr := range addresses {
		connection, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
		if err == nil {
			return connection, nil
		}
		last = err
	}
	return nil, last
}

func NewPublicClient() *http.Client {
	return &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			DialContext: publicDial, ForceAttemptHTTP2: true,
			IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 5 * time.Second,
			ResponseHeaderTimeout: 12 * time.Second, MaxIdleConns: 24,
		},
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= 3 || !strings.EqualFold(request.URL.Hostname(), via[0].URL.Hostname()) {
				return http.ErrUseLastResponse
			}
			_, err := publicURL(request.URL.String())
			return err
		},
	}
}

type limiter struct {
	mutex sync.Mutex
	next  map[string]time.Time
}

func (limit *limiter) wait(ctx context.Context, key string, rpm int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	limit.mutex.Lock()
	defer limit.mutex.Unlock()
	now := time.Now()
	ready := limit.next[key]
	if ready.After(now) {
		return ErrRateLimited
	}
	limit.next[key] = now.Add(time.Minute / time.Duration(rpm))
	for name, until := range limit.next {
		if !until.After(now) {
			delete(limit.next, name)
		}
	}
	return nil
}

type fetcher struct {
	client *http.Client
}

func (fetch fetcher) get(ctx context.Context, endpoint string) ([]byte, error) {
	if _, err := publicURL(endpoint); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, ErrInvalidURL
	}
	request.Header.Set("User-Agent", "JobPilot/1.0 (public job board reader)")
	response, err := fetch.client.Do(request)
	if err != nil {
		return nil, errors.New("could not read job source")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("job source returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxFeedBytes+1))
	if err != nil || len(body) > maxFeedBytes {
		return nil, errors.New("job source response exceeded its size limit or could not be read")
	}
	return body, nil
}
