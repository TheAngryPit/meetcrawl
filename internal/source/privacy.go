package source

// PrivacyClass controls agent visibility. It is set by config rules, never inferred from content.
type PrivacyClass string

const (
	PrivacyPrivate    PrivacyClass = "private"
	PrivacyRestricted PrivacyClass = "restricted"
	PrivacyShareable  PrivacyClass = "shareable"
)

func (p PrivacyClass) String() string { return string(p) }

func (p PrivacyClass) Valid() bool {
	switch p {
	case PrivacyPrivate, PrivacyRestricted, PrivacyShareable:
		return true
	default:
		return false
	}
}
