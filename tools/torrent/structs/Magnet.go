package structs

import "encoding/base32"
import "encoding/hex"
import "errors"
import "fmt"
import "net/url"
import "slices"
import "strings"
import "torrent/utils"

type Magnet struct {
	ExactTopic  string   `url:"xt"`
	ExactSource string   `url:"xs"`
	ExactLength string   `url:"xl"`
	DisplayName string   `url:"dn"`
	Trackers    []string `url:"tr"`
	WebSeeds    []string `url:"ws"`
}

func NewMagnet(raw string) Magnet {

	var magnet Magnet

	magnet.Trackers = make([]string, 0)
	magnet.WebSeeds = make([]string, 0)

	magnet.Parse(raw)

	return magnet

}

func (magnet *Magnet) Parse(raw string) {

	if !strings.HasPrefix(raw, "magnet:?") {
		return
	}

	values, err := url.ParseQuery(raw[len("magnet:?"):])

	if err != nil && len(values) == 0 {
		return
	}

	for _, exactTopic := range values["xt"] {

		if strings.HasPrefix(strings.ToLower(exactTopic), "urn:btih:") {

			if magnet.ExactTopic == "" {
				magnet.ExactTopic = "urn:btih:" + exactTopic[len("urn:btih:"):]
			}

		}

	}

	for _, exactLength := range values["xl"] {

		if magnet.ExactLength == "" && utils.IsNumber(exactLength) {
			magnet.ExactLength = exactLength
		}

	}

	for _, exactSource := range values["xs"] {

		if magnet.ExactSource == "" && (strings.HasPrefix(exactSource, "http://") || strings.HasPrefix(exactSource, "https://")) {
			magnet.ExactSource = exactSource
		}

	}

	for _, displayName := range values["dn"] {

		if magnet.DisplayName == "" {
			magnet.DisplayName = strings.TrimSpace(displayName)
		}

	}

	for _, tracker := range values["tr"] {
		magnet.AddTracker(tracker)
	}

	for _, webSeed := range values["ws"] {
		magnet.AddWebSeed(webSeed)
	}

}

func (magnet *Magnet) AddTracker(tracker string) {

	tracker = strings.TrimSpace(tracker)

	if isTrackerURL(tracker) {

		if !slices.Contains(magnet.Trackers, tracker) {
			magnet.Trackers = append(magnet.Trackers, tracker)
		}

	}

}

func (magnet *Magnet) AddWebSeed(webSeed string) {

	webSeed = strings.TrimSpace(webSeed)

	if isWebSeedURL(webSeed) {

		if !slices.Contains(magnet.WebSeeds, webSeed) {
			magnet.WebSeeds = append(magnet.WebSeeds, webSeed)
		}

	}

}

func (magnet *Magnet) InfoHash() ([20]byte, error) {

	var result [20]byte

	if !strings.HasPrefix(strings.ToLower(magnet.ExactTopic), "urn:btih:") {
		return result, errors.New("magnet: missing urn:btih exact topic")
	}

	value := magnet.ExactTopic[len("urn:btih:"):]

	switch len(value) {

	case 40:

		decoded, err := hex.DecodeString(value)

		if err != nil {
			return result, fmt.Errorf("magnet: invalid hex info hash: %w", err)
		}

		copy(result[:], decoded)

	case 32:

		decoded, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(value))

		if err != nil {
			return result, fmt.Errorf("magnet: invalid base32 info hash: %w", err)
		}

		copy(result[:], decoded)

	default:
		return result, fmt.Errorf("magnet: invalid info hash length %d", len(value))

	}

	return result, nil

}

func (magnet *Magnet) Render() string {

	if !strings.HasPrefix(strings.ToLower(magnet.ExactTopic), "urn:btih:") {
		return ""
	}

	var result strings.Builder

	result.WriteString("magnet:?xt=")
	result.WriteString(escapeMagnetValue(magnet.ExactTopic))

	if magnet.DisplayName != "" {
		result.WriteString("&dn=")
		result.WriteString(escapeMagnetValue(magnet.DisplayName))
	}

	if magnet.ExactLength != "" {
		result.WriteString("&xl=")
		result.WriteString(escapeMagnetValue(magnet.ExactLength))
	}

	if magnet.ExactSource != "" {
		result.WriteString("&xs=")
		result.WriteString(escapeMagnetValue(magnet.ExactSource))
	}

	for _, tracker := range magnet.Trackers {
		result.WriteString("&tr=")
		result.WriteString(escapeMagnetValue(tracker))
	}

	for _, webSeed := range magnet.WebSeeds {
		result.WriteString("&ws=")
		result.WriteString(escapeMagnetValue(webSeed))
	}

	return result.String()

}

func isTrackerURL(value string) bool {

	value = strings.ToLower(strings.TrimSpace(value))

	return strings.HasPrefix(value, "http://") ||
		strings.HasPrefix(value, "https://") ||
		strings.HasPrefix(value, "udp://")

}

func isWebSeedURL(value string) bool {

	value = strings.ToLower(strings.TrimSpace(value))

	return strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://")

}

func escapeMagnetValue(value string) string {

	escaped := url.QueryEscape(value)

	escaped = strings.ReplaceAll(escaped, "%3A", ":")
	escaped = strings.ReplaceAll(escaped, "%2F", "/")

	return escaped

}
