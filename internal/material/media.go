package material

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"
)

var errMedia = errors.New("media download unavailable")

func publicMediaAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.Zone() != "" {
		return false
	}
	for _, block := range []string{"100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16"} {
		if netip.MustParsePrefix(block).Contains(ip) {
			return false
		}
	}
	return true
}

var mediaDialer = net.Dialer{Timeout: 20 * time.Second, Control: func(_, addr string, _ syscall.RawConn) error {
	target, err := netip.ParseAddrPort(addr)
	if err != nil || !publicMediaAddress(target.Addr()) {
		return errMedia
	}
	return nil
}}

var mediaClient = http.Client{
	Transport:     &http.Transport{DialContext: mediaDialer.DialContext, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: time.Minute, DisableCompression: true, IdleConnTimeout: time.Minute},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func OpenMedia(ctx context.Context, location string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return nil, errMedia
	}
	u := req.URL
	if u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Host != u.Hostname() {
		return nil, errMedia
	}
	host := strings.ToLower(u.Hostname())
	if !strings.HasSuffix(host, ".grain.com") && !strings.HasSuffix(host, ".amazonaws.com") && !strings.HasSuffix(host, ".cloudfront.net") && host != "storage.googleapis.com" {
		return nil, errMedia
	}
	resp, err := mediaClient.Do(req)
	if err != nil {
		return nil, errMedia
	}
	return resp, nil
}
