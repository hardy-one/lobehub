package app

import (
	"crypto/rand"
	"strings"
)

const (
	agentIDAlphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	agentIDSize     = 12
)

func randomBase36(size int) (string, error) {
	// Rejection sampling keeps the distribution uniform over the alphabet.
	limit := byte(256 - (256 % len(agentIDAlphabet)))
	buf := make([]byte, 0, size)
	batch := make([]byte, size)
	for len(buf) < size {
		if _, err := rand.Read(batch); err != nil {
			return "", err
		}
		for _, value := range batch {
			if value >= limit {
				continue
			}
			buf = append(buf, agentIDAlphabet[int(value)%len(agentIDAlphabet)])
			if len(buf) == size {
				break
			}
		}
		// Keep allocating if rejection consumed too much of the batch.
		batch = make([]byte, size-len(buf))
	}
	return string(buf), nil
}

// generateAgentID mirrors idGenerator('agents'): the `agt_` prefix plus 12
// random lowercase alphanumeric characters.
func generateAgentID() (string, error) {
	random, err := randomBase36(agentIDSize)
	if err != nil {
		return "", err
	}
	return "agt_" + random, nil
}

// generateAgentSlug mirrors randomSlug(3): three lowercase alphanumeric
// groups joined by hyphens, matching AGENT_SLUG_PATTERN.
func generateAgentSlug() (string, error) {
	random, err := randomBase36(12)
	if err != nil {
		return "", err
	}
	return strings.Join([]string{random[0:4], random[4:8], random[8:12]}, "-"), nil
}

// generateCronJobID mirrors idGenerator('agentCronJobs'): `cron_` + 12 random
// lowercase alphanumeric characters.
func generateCronJobID() (string, error) {
	random, err := randomBase36(12)
	if err != nil {
		return "", err
	}
	return "cron_" + random, nil
}

// generateHistoryJobID mirrors idGenerator('agentHistoryJobs'): `ahj_` + 12
// random lowercase alphanumeric characters.
func generateHistoryJobID() (string, error) {
	random, err := randomBase36(12)
	if err != nil {
		return "", err
	}
	return "ahj_" + random, nil
}
