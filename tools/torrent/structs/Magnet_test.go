package structs

import "encoding/base32"
import "encoding/hex"
import "net/url"
import "strings"
import "testing"

func TestMagnetParseAndRender(t *testing.T) {

	raw := "magnet:?xt=urn:btih:a55ac5f0580c53777cfa765d1f86e50dcac50fc0" +
		"&dn=My+Torrent%2BName" +
		"&xl=12345" +
		"&tr=udp%3A%2F%2Ftracker.example%3A1337%2Fannounce" +
		"&tr=http%3A%2F%2Ftracker.example%2Fannounce%3Fa%3D1%26b%3D2" +
		"&ws=http%3A%2F%2Fseed.example%2Ffile.bin"

	magnet := NewMagnet(raw)

	if magnet.ExactTopic != "urn:btih:a55ac5f0580c53777cfa765d1f86e50dcac50fc0" {
		t.Fatalf("unexpected exact topic: %q", magnet.ExactTopic)
	}

	if magnet.DisplayName != "My Torrent+Name" {
		t.Fatalf("unexpected display name: %q", magnet.DisplayName)
	}

	if magnet.ExactLength != "12345" {
		t.Fatalf("unexpected exact length: %q", magnet.ExactLength)
	}

	if len(magnet.Trackers) != 2 {
		t.Fatalf("unexpected trackers: %#v", magnet.Trackers)
	}

	if magnet.Trackers[0] != "udp://tracker.example:1337/announce" {
		t.Fatalf("unexpected tracker: %q", magnet.Trackers[0])
	}

	if magnet.Trackers[1] != "http://tracker.example/announce?a=1&b=2" {
		t.Fatalf("unexpected tracker: %q", magnet.Trackers[1])
	}

	if len(magnet.WebSeeds) != 1 || magnet.WebSeeds[0] != "http://seed.example/file.bin" {
		t.Fatalf("unexpected web seeds: %#v", magnet.WebSeeds)
	}

	rendered := magnet.Render()

	if !strings.HasPrefix(rendered, "magnet:?xt=urn:btih:") {
		t.Fatalf("unexpected rendered magnet: %q", rendered)
	}

	values, err := url.ParseQuery(rendered[len("magnet:?"):])

	if err != nil {
		t.Fatal(err)
	}

	if values.Get("xt") != magnet.ExactTopic {
		t.Fatalf("rendered xt mismatch: %q", values.Get("xt"))
	}

	if values.Get("dn") != "My Torrent+Name" {
		t.Fatalf("rendered dn mismatch: %q", values.Get("dn"))
	}

	if values.Get("xl") != "12345" {
		t.Fatalf("rendered xl mismatch: %q", values.Get("xl"))
	}

	trackers := values["tr"]

	if len(trackers) != 2 || trackers[0] != magnet.Trackers[0] || trackers[1] != magnet.Trackers[1] {
		t.Fatalf("rendered trackers mismatch: %#v", trackers)
	}

	webSeeds := values["ws"]

	if len(webSeeds) != 1 || webSeeds[0] != magnet.WebSeeds[0] {
		t.Fatalf("rendered web seeds mismatch: %#v", webSeeds)
	}

}

func TestMagnetInfoHashHex(t *testing.T) {

	magnet := NewMagnet("magnet:?xt=urn:btih:a55ac5f0580c53777cfa765d1f86e50dcac50fc0")

	hash, err := magnet.InfoHash()

	if err != nil {
		t.Fatal(err)
	}

	expected, _ := hex.DecodeString("a55ac5f0580c53777cfa765d1f86e50dcac50fc0")

	if string(hash[:]) != string(expected) {
		t.Fatalf("unexpected hash: %x", hash)
	}

}

func TestMagnetInfoHashBase32(t *testing.T) {

	expected, _ := hex.DecodeString("a55ac5f0580c53777cfa765d1f86e50dcac50fc0")

	encoded := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(expected)

	magnet := NewMagnet("magnet:?xt=urn:btih:" + encoded)

	hash, err := magnet.InfoHash()

	if err != nil {
		t.Fatal(err)
	}

	if string(hash[:]) != string(expected) {
		t.Fatalf("unexpected hash: %x", hash)
	}

}

func TestMagnetInfoHashInvalid(t *testing.T) {

	inputs := []string{
		"magnet:?xt=urn:btih:short",
		"magnet:?xt=urn:btih:zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
	}

	for _, input := range inputs {

		magnet := NewMagnet(input)

		if _, err := magnet.InfoHash(); err == nil {
			t.Fatalf("expected info hash error for %q", input)
		}

	}

}

func TestMagnetTrackerDeduplication(t *testing.T) {

	magnet := NewMagnet("magnet:?xt=urn:btih:a55ac5f0580c53777cfa765d1f86e50dcac50fc0")

	magnet.AddTracker("udp://tracker.example:1337/announce")
	magnet.AddTracker("udp://tracker.example:1337/announce")
	magnet.AddTracker("ftp://tracker.example/announce")

	if len(magnet.Trackers) != 1 {
		t.Fatalf("unexpected trackers: %#v", magnet.Trackers)
	}

	magnet.AddWebSeed("https://seed.example/file.bin")
	magnet.AddWebSeed("https://seed.example/file.bin")
	magnet.AddWebSeed("udp://seed.example/file.bin")

	if len(magnet.WebSeeds) != 1 {
		t.Fatalf("unexpected web seeds: %#v", magnet.WebSeeds)
	}

}

func TestMagnetRenderEmpty(t *testing.T) {

	magnet := NewMagnet("not a magnet")

	if rendered := magnet.Render(); rendered != "" {
		t.Fatalf("expected empty render, got %q", rendered)
	}

}
