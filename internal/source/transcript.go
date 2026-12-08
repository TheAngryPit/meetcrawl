package source

import (
	"errors"
	"fmt"
)

var ErrHTTPNotFound = errors.New("http 404")

func SkippedDetail(skipped int, noun string) string {
	if skipped == 0 {
		return ""
	}
	return fmt.Sprintf("skipped %d %s without a transcript", skipped, noun)
}
