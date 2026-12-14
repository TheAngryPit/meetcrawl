package privacy

import (
	"fmt"

	"github.com/TheAngryPit/meetcrawl/internal/adapters/registry"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

// Rule assigns a privacy class from config; content is never inspected.
type Rule struct {
	TitleRegex   string              `toml:"title_regex,omitempty"`
	CalendarICal string              `toml:"calendar_ical,omitempty"`
	Source       source.Kind         `toml:"source,omitempty"`
	Class        source.PrivacyClass `toml:"class"`
}

// Config holds privacy rules loaded from meetcrawl config.
type Config struct {
	Rules []Rule `toml:"rules"`
}

// Validate refuses rules that could never match, so a rule is never silently skipped.
func (c Config) Validate() error {
	for i, rule := range c.Rules {
		if rule.TitleRegex != "" {
			return fmt.Errorf("privacy: rule %d: title_regex is not supported because titles are not indexed; use source or calendar_ical", i+1)
		}
		if !rule.Class.Valid() {
			return fmt.Errorf("privacy: rule %d: unknown class %q, use private, restricted or shareable", i+1, rule.Class)
		}
		if rule.Source != "" && !registry.RegisteredKind(rule.Source) {
			return fmt.Errorf("privacy: rule %d: unknown source kind %q, see meetcrawl --json doctor", i+1, rule.Source)
		}
	}
	return nil
}

// ClassFor returns the configured class for row, or private when no rule matches.
func (c Config) ClassFor(row crawler.Row) source.PrivacyClass {
	for _, rule := range c.Rules {
		if rule.Source != "" && rule.Source != row.Source {
			continue
		}
		if rule.CalendarICal != "" && rule.CalendarICal != row.Occurrence().ICalUID {
			continue
		}
		return rule.Class
	}
	return source.PrivacyPrivate
}
