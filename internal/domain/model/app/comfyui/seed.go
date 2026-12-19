package comfyui

import (
	"math/rand/v2"
	"time"
)

// MaxSeed is the largest seed accepted by ComfyUI and PostgreSQL INTEGER
// (2^31 - 1). Mirrors MAX_SEED used by @lobechat/utils generateUniqueSeeds.
const MaxSeed int64 = 2147483647

// GenerateUniqueSeeds returns count distinct seeds in [0, MaxSeed].
// The baseline seeds an Xoroshiro128+ generator with the current timestamp;
// only the 31-bit range and uniqueness requirements are part of the contract.
func GenerateUniqueSeeds(count int) []int64 {
	if count <= 0 {
		return []int64{}
	}

	now := uint64(time.Now().UnixNano())
	rng := rand.New(rand.NewPCG(now, now>>32))

	seeds := make([]int64, 0, count)
	seen := make(map[int64]struct{}, count)
	for len(seeds) < count {
		value := rng.Int64N(MaxSeed + 1)
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		seeds = append(seeds, value)
	}
	return seeds
}
