package utils

import "math/rand/v2"

func AddRandomGenerator() func() *rand.Rand {
	return func() *rand.Rand { return rand.New(constantRandomSource{}) } //nolint:gosec // deterministic constant RNG for reproducible tests
}

type constantRandomSource struct {
}

func (c constantRandomSource) Uint64() uint64 {
	return 835376091
}
