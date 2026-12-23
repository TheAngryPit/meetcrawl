package material

import (
	"bufio"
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

func MediaClient() http.Client { return mediaClient }

func OpenMedia(ctx context.Context, location, provider string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return nil, errMedia
	}
	u := req.URL
	if u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Host != u.Hostname() {
		return nil, errMedia
	}
	host := strings.ToLower(u.Hostname())
	allowed := provider == "fathom" && host == "media.fathom.ai" ||
		provider == "otter" && strings.HasSuffix(host, ".otter.ai") ||
		provider == "grain" && strings.HasSuffix(host, ".grain.com") ||
		provider == "fireflies" && strings.HasSuffix(host, ".fireflies.ai") ||
		provider == "tldv" && strings.HasSuffix(host, ".tldv.io") ||
		provider == "circleback" && strings.HasSuffix(host, ".circleback.ai")
	if !allowed && !strings.HasSuffix(host, ".amazonaws.com") && !strings.HasSuffix(host, ".cloudfront.net") && host != "storage.googleapis.com" {
		return nil, errMedia
	}
	resp, err := mediaClient.Do(req)
	if err != nil {
		return nil, errMedia
	}
	return resp, nil
}

func (sink *Capture) Download(ctx context.Context, provider, id, asset string, location *string) {
	if location == nil || *location == "" {
		sink.Skip(Unavailable)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	res, err := OpenMedia(ctx, *location, provider)
	if err != nil {
		sink.Skip(Failed)
		return
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		sink.Skip(Missing)
		return
	}
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Range") != "" {
		sink.Skip(Failed)
		return
	}
	if res.ContentLength == 0 || res.ContentLength > MaxSize {
		sink.Skip(Invalid)
		return
	}
	r := bufio.NewReader(res.Body)
	head, err := r.Peek(12)
	if err != nil {
		sink.Skip(Invalid)
		return
	}
	mime := "video/mp4"
	if asset == "audio" {
		mime = "audio/mpeg"
		switch {
		case string(head[:3]) == "ID3" && head[3] >= 2 && head[3] <= 4, head[0] == 0xff && head[1]&0xe6 == 0xe2 && head[2]&0xf0 != 0xf0 && head[2]&12 != 12:
		case string(head[4:8]) == "ftyp" && string(head[8:12]) == "M4A ":
			mime = "audio/mp4"
		case string(head[:4]) == "RIFF" && string(head[8:12]) == "WAVE":
			mime = "audio/wav"
		default:
			sink.Skip(Invalid)
			return
		}
	} else if string(head[4:8]) != "ftyp" {
		sink.Skip(Invalid)
		return
	}
	sink.Add(File{SourceID: id, AssetID: asset, Revision: "provider-unspecified", Kind: "recording", ContentType: mime, Size: res.ContentLength}, r)
}
