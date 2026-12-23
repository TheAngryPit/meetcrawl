package archive

import (
	"context"

	"github.com/TheAngryPit/meetcrawl/internal/material"
)

func (s *Store) CaptureFiles(ctx context.Context, visit func(*material.Capture) error) (material.Report, error) {
	return material.Run(ctx, s.inner.DB(), visit)
}
