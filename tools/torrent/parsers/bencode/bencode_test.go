package bencode

import "bytes"
import "errors"
import "io"
import "strings"
import "testing"

func TestDecodeInteger(t *testing.T) {

	cases := map[string]int64{
		"i0e":                    0,
		"i42e":                   42,
		"i-42e":                  -42,
		"i9223372036854775807e":  9223372036854775807,
		"i-9223372036854775808e": -9223372036854775808,
	}

	for input, expected := range cases {

		value, err := Decode([]byte(input))

		if err != nil {
			t.Fatalf("Decode(%q) returned error: %v", input, err)
		}

		if value.Kind != KindInteger || value.Int != expected {
			t.Fatalf("Decode(%q) = %#v, expected %d", input, value, expected)
		}

	}

}

func TestDecodeInvalidInteger(t *testing.T) {

	inputs := []string{
		"ie",
		"i-e",
		"i-0e",
		"i03e",
		"i+1e",
		"i1",
		"i1xe",
		"i999999999999999999999999e",
	}

	for _, input := range inputs {

		if _, err := Decode([]byte(input)); err == nil {
			t.Fatalf("Decode(%q) expected an error", input)
		}

	}

}

func TestDecodeString(t *testing.T) {

	value, err := Decode([]byte("4:spam"))

	if err != nil {
		t.Fatal(err)
	}

	if value.Kind != KindString || string(value.Bytes) != "spam" {
		t.Fatalf("unexpected value: %#v", value)
	}

	value, err = Decode([]byte("0:"))

	if err != nil {
		t.Fatal(err)
	}

	if value.Kind != KindString || len(value.Bytes) != 0 {
		t.Fatalf("unexpected empty string: %#v", value)
	}

	value, err = Decode(append([]byte("4:"), []byte{0x00, 0xff, 'a', 'b'}...))

	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(value.Bytes, []byte{0x00, 0xff, 'a', 'b'}) {
		t.Fatalf("binary string was not preserved: %v", value.Bytes)
	}

}

func TestDecodeInvalidString(t *testing.T) {

	inputs := []string{
		"4:spa",
		"03:abc",
		":abc",
		"4spam",
		"99999999999999999999:abc",
	}

	for _, input := range inputs {

		if _, err := Decode([]byte(input)); err == nil {
			t.Fatalf("Decode(%q) expected an error", input)
		}

	}

}

func TestDecodeListAndDictionary(t *testing.T) {

	list, err := Decode([]byte("l4:spami42ee"))

	if err != nil {
		t.Fatal(err)
	}

	if list.Kind != KindList || len(list.List) != 2 {
		t.Fatalf("unexpected list: %#v", list)
	}

	if string(list.List[0].Bytes) != "spam" || list.List[1].Int != 42 {
		t.Fatalf("unexpected list values: %#v", list.List)
	}

	dict, err := Decode([]byte("d3:bar4:spam3:fooi42ee"))

	if err != nil {
		t.Fatal(err)
	}

	if dict.Kind != KindDictionary {
		t.Fatalf("unexpected dict: %#v", dict)
	}

	if string(dict.Get("bar").Bytes) != "spam" || dict.Get("foo").Int != 42 {
		t.Fatalf("unexpected dict values: %#v", dict.Dict)
	}

}

func TestDecodeUnsortedDictionary(t *testing.T) {

	dict, err := Decode([]byte("d3:foo3:bar3:quxi1ee"))

	if err != nil {
		t.Fatal(err)
	}

	if string(dict.Get("foo").Bytes) != "bar" || dict.Get("qux").Int != 1 {
		t.Fatalf("unexpected dict values: %#v", dict.Dict)
	}

}

func TestDecodeRejectsDuplicateDictionaryKeys(t *testing.T) {

	if _, err := Decode([]byte("d1:ai1e1:ai2ee")); err == nil {
		t.Fatal("expected duplicate dictionary key error")
	}

}

func TestDecodeRejectsNonStringDictionaryKey(t *testing.T) {

	if _, err := Decode([]byte("di1ei2ee")); err == nil {
		t.Fatal("expected non-string dictionary key error")
	}

}

func TestDecodePrefix(t *testing.T) {

	value, consumed, err := DecodePrefix([]byte("4:spamTRAILING"))

	if err != nil {
		t.Fatal(err)
	}

	if string(value.Bytes) != "spam" || consumed != 6 {
		t.Fatalf("unexpected prefix result: value=%q consumed=%d", string(value.Bytes), consumed)
	}

	_, _, err = DecodePrefix([]byte(""))

	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected unexpected EOF, got %v", err)
	}

}

func TestDecodeRejectsTrailingData(t *testing.T) {

	if _, err := Decode([]byte("i1ei2e")); err == nil {
		t.Fatal("expected trailing data error")
	}

}

func TestDecodeDepthLimit(t *testing.T) {

	input := strings.Repeat("l", 5) + strings.Repeat("e", 5)

	if _, err := DecodeWithDepth([]byte(input), 3); err == nil {
		t.Fatal("expected depth limit error")
	}

	if _, err := DecodeWithDepth([]byte(input), 4); err != nil {
		t.Fatalf("unexpected depth error: %v", err)
	}

}

func TestEncodeSortsDictionaryKeys(t *testing.T) {

	value := NewDict()
	value.Set("b", NewInteger(2))
	value.Set("a", NewInteger(1))

	encoded, err := value.Encode()

	if err != nil {
		t.Fatal(err)
	}

	if string(encoded) != "d1:ai1e1:bi2ee" {
		t.Fatalf("unexpected encoding: %q", string(encoded))
	}

}

func TestEncodeRoundTrip(t *testing.T) {

	inputs := []string{
		"i42e",
		"4:spam",
		"l4:spami42ee",
		"d3:bar4:spam3:fooi42ee",
	}

	for _, input := range inputs {

		value, err := Decode([]byte(input))

		if err != nil {
			t.Fatal(err)
		}

		encoded, err := value.Encode()

		if err != nil {
			t.Fatal(err)
		}

		if string(encoded) != input {
			t.Fatalf("round trip mismatch: %q != %q", string(encoded), input)
		}

	}

}

func TestEncodePreservesRawValues(t *testing.T) {

	value, err := Decode([]byte("d4:infod1:ai1eee"))

	if err != nil {
		t.Fatal(err)
	}

	info := value.Get("info")

	if info == nil || len(info.Raw) == 0 {
		t.Fatal("info raw bytes were not preserved")
	}

	outer := NewDict()
	outer.Set("info", info)

	encoded, err := outer.Encode()

	if err != nil {
		t.Fatal(err)
	}

	if string(encoded) != "d4:infod1:ai1eee" {
		t.Fatalf("raw value was not preserved: %q", string(encoded))
	}

}

func TestDecodeReaderLimit(t *testing.T) {

	if _, err := DecodeReader(strings.NewReader("4:spam"), 3); err == nil {
		t.Fatal("expected reader limit error")
	}

	value, err := DecodeReader(strings.NewReader("4:spam"), 6)

	if err != nil {
		t.Fatal(err)
	}

	if string(value.Bytes) != "spam" {
		t.Fatalf("unexpected value: %#v", value)
	}

}

func TestValueAccessors(t *testing.T) {

	value := NewDict()
	value.Set("number", NewInteger(7))
	value.Set("text", NewString("hello"))

	if number, err := value.Get("number").AsInt(); err != nil || number != 7 {
		t.Fatalf("unexpected integer: %d %v", number, err)
	}

	if text, err := value.Get("text").AsString(); err != nil || text != "hello" {
		t.Fatalf("unexpected string: %q %v", text, err)
	}

	if _, err := value.Get("missing").AsInt(); err == nil {
		t.Fatal("expected error for missing key")
	}

	if _, err := NewInteger(1).AsString(); err == nil {
		t.Fatal("expected type error")
	}

}
