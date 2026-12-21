package app

func generateEvalPrefixedID(prefix string) (string, error) {
	random, err := randomBase36(12)
	if err != nil {
		return "", err
	}
	return prefix + random, nil
}
