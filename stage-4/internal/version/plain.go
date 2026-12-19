package version

// plainKey encodes MAJOR.MINOR.PATCH.
func plainKey(key []byte, text string) ([]byte, bool) {
	return appendNumbers(key, text, 3, 3)
}
