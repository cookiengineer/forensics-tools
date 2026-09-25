package textgrid

import (
	"bufio"
	"bytes"
	"strconv"
	"strings"
)

// PhonemeJSON is the output structure
type PhonemeJSON struct {
	Length   int      `json:"length"`   // duration in milliseconds
	Phones   []string `json:"phones"`   // phoneme labels
	Phonemes []string `json:"phonemes"` // phoneme labels
	Timeline []int    `json:"timeline"` // start times in milliseconds
}

// ParseTextGridBytes parses a TextGrid from a byte slice and returns the JSON struct.
// tierName is the name of the tier you want to parse, e.g., "phones" or "words".
func Parse(data []byte, tierName string) (*PhonemeJSON, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))

	var globalXmin, globalXmax float64
	var phonemes []string
	var timeline []int

	var currentTier string
	var parsingTier bool
	var currentXmin float64

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		// capture global duration (only top-level xmin/xmax)
		if strings.HasPrefix(line, "xmin =") && currentTier == "" {
			parts := strings.Split(line, "=")
			if len(parts) == 2 {
				globalXmin, _ = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			}
		}
		if strings.HasPrefix(line, "xmax =") && currentTier == "" {
			parts := strings.Split(line, "=")
			if len(parts) == 2 {
				globalXmax, _ = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			}
		}

		// detect tier start
		if strings.HasPrefix(line, "item [") {
			currentTier = ""
			parsingTier = false
			continue
		}

		// detect tier name
		if strings.HasPrefix(line, "name =") {
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 {
				currentTier = strings.Trim(strings.TrimSpace(parts[1]), `"`)
			}
			if currentTier == tierName {
				parsingTier = true
			} else {
				parsingTier = false
			}
			continue
		}

		// only parse lines if we are inside the correct tier
		if parsingTier {
			if strings.HasPrefix(line, "xmin =") {
				parts := strings.Split(line, "=")
				if len(parts) == 2 {
					currentXmin, _ = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
				}
			} else if strings.HasPrefix(line, "text =") {
				parts := strings.SplitN(line, "=", 2)
				if len(parts) == 2 {
					text := strings.Trim(strings.TrimSpace(parts[1]), `"`)
					if text != "" {
						phonemes = append(phonemes, text)
						timeline = append(timeline, int(currentXmin*1000))
					}
				}
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return &PhonemeJSON{
		Length:   int((globalXmax - globalXmin) * 1000),
		Phones:   phonemes,
		Phonemes: MapPhonemes(phonemes),
		Timeline: timeline,
	}, nil
}
