package textgrid

import "strings"

// MapPhonemes ensures all phonemes map to your avatar-supported ASCII set.
func MapPhonemes(input []string) []string {
	mapped := make([]string, len(input))

	// Map IPA to avatar-supported ASCII phonemes
	ipaToASCII := map[string]string{
		// vowels
		"i": "i", "ɪ": "i", "iː": "i",
		"e": "e", "ɛ": "e", "é": "e", "É": "e", "eɪ": "ea",
		"æ": "a", "a": "a", "ɑ": "a", "ʌ": "a", "ɑː": "a",
		"o": "o", "ɔ": "o", "ɔː": "o", "oʊ": "ou",
		"u": "u", "ʊ": "u", "uː": "u", "aʊ": "ou",
		"ə": "e", "ɜ": "e", "ɐ": "a", "ɒ": "o",
		"ɪə": "i", "eə": "ea", "ʊə": "ou",

		// consonants
		"p": "p", "b": "b", "t": "t", "d": "d", "k": "k", "g": "g", "ɡ": "g",
		"m": "m", "n": "n", "ŋ": "n", "ɲ": "n",
		"s": "s", "z": "z", "ʃ": "sh", "ʒ": "j", "tʃ": "ch", "dʒ": "j",
		"f": "f", "v": "v", "θ": "th", "ð": "th",
		"l": "l", "r": "r", "w": "w", "j": "y", "y": "y", "h": "h",
		"ʎ": "l", // approximate
		"ʔ": "c", // glottal stop
	}

	for i, ph := range input {
		ph = strings.TrimSpace(ph)
		if ph == "" {
			mapped[i] = ""
			continue
		}

		if mappedPh, ok := ipaToASCII[ph]; ok {
			mapped[i] = mappedPh
		} else {
			// fallback: first ASCII character a-z
			mapped[i] = fallbackASCII(ph)
		}
	}

	return mapped
}

// fallbackASCII strips non-ASCII and returns first ASCII letter or "c"
func fallbackASCII(s string) string {
	for _, r := range s {
		if r >= 'a' && r <= 'z' {
			return string(r)
		}
		if r >= 'A' && r <= 'Z' {
			return strings.ToLower(string(r))
		}
	}
	return "c"
}
