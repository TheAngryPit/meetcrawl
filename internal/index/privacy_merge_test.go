package index

import (
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/source"
)

func TestMergedMeetingTakesTheStrictestClass(t *testing.T) {
	const s, p, r = source.PrivacyShareable, source.PrivacyPrivate, source.PrivacyRestricted
	for _, tc := range []struct {
		classes []source.PrivacyClass
		want    source.PrivacyClass
	}{
		{nil, p},
		{[]source.PrivacyClass{s, s}, s},
		{[]source.PrivacyClass{s, p}, p},
		{[]source.PrivacyClass{p, s}, p},
		{[]source.PrivacyClass{s, r, p}, r},
	} {
		if got := StrictestPrivacy(tc.classes); got != tc.want {
			t.Errorf("StrictestPrivacy(%v) = %q, want %q", tc.classes, got, tc.want)
		}
	}
}
