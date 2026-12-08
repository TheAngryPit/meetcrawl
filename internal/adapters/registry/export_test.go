package registry

import (
	"context"

	"github.com/TheAngryPit/meetcrawl/internal/secret"
)

func Unregister(name Name) {
	delete(byName, name)
	filtered := regOrder[:0]
	for _, n := range regOrder {
		if n != name {
			filtered = append(filtered, n)
		}
	}
	regOrder = filtered
}

type MapSecrets map[string]string

func (m MapSecrets) Resolve(_ context.Context, ref string) (string, error) {
	if v := m[ref]; v != "" {
		return v, nil
	}
	return "", secret.ErrNotFound
}
