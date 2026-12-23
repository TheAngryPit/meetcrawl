package material

import (
	"context"
	"net/netip"
	"testing"
)

func TestMediaRejectsPrivateDestinations(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "0.0.0.0", "10.3.2.1", "100.64.1.1", "169.254.169.254", "::1", "fc00::1", "fe80::4", "::ffff:192.168.1.1", "64:ff9b::a00:1"} {
		if publicMediaAddress(netip.MustParseAddr(raw)) {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{"http://media.grain.com/clip", "https://media.grain.com:9443/clip", "https://user@media.grain.com/clip", "https://grain.com.invalid/clip", "file:///tmp/clip", "/clip"} {
		if _, err := OpenMedia(context.Background(), raw, "grain"); err != errMedia {
			t.Errorf("unexpected result for %q: %v", raw, err)
		}
	}
}

func TestFathomMediaHostIsProviderSpecific(t *testing.T) {
	for _, tc := range []struct{ provider, host string }{
		{"pocket", "media.fathom.ai"}, {"fathom", "media.fathom.ai.invalid"}, {"fathom", "other.fathom.ai"},
	} {
		if _, err := OpenMedia(t.Context(), "https://"+tc.host+"/clip", tc.provider); err != errMedia {
			t.Fatalf("accepted %s for %s", tc.host, tc.provider)
		}
	}
}
