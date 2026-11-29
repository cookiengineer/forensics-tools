package bencode

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
)

type Kind uint8

const (
	KindInteger Kind = iota
	KindString
	KindList
	KindDictionary
)

const (
	DefaultMaxDepth  = 1000
	DefaultMaxSize   = 64 << 20
	MaxStringLength  = 32 << 20
	MaxIntegerDigits = 20
)

type Value struct {
	Kind  Kind
	Int   int64
	Bytes []byte
	List  []*Value
	Dict  map[string]*Value
	Raw   []byte
}

func NewInteger(value int64) *Value {

	return &Value{Kind: KindInteger, Int: value}

}

func NewString(value string) *Value {

	return &Value{Kind: KindString, Bytes: []byte(value)}

}

func NewBytes(value []byte) *Value {

	return &Value{Kind: KindString, Bytes: value}

}

func NewList(values ...*Value) *Value {

	return &Value{Kind: KindList, List: values}

}

func NewDict() *Value {

	return &Value{Kind: KindDictionary, Dict: make(map[string]*Value)}

}

func (value *Value) Set(key string, child *Value) {

	if value.Kind != KindDictionary {
		return
	}

	if value.Dict == nil {
		value.Dict = make(map[string]*Value)
	}

	value.Dict[key] = child
	value.Raw = nil

}

func (value *Value) Get(key string) *Value {

	if value == nil || value.Kind != KindDictionary {
		return nil
	}

	return value.Dict[key]

}

func (value *Value) IsInteger() bool {

	return value != nil && value.Kind == KindInteger

}

func (value *Value) IsString() bool {

	return value != nil && value.Kind == KindString

}

func (value *Value) IsList() bool {

	return value != nil && value.Kind == KindList

}

func (value *Value) IsDictionary() bool {

	return value != nil && value.Kind == KindDictionary

}

func (value *Value) AsInt() (int64, error) {

	if value == nil || value.Kind != KindInteger {
		return 0, errors.New("bencode: value is not an integer")
	}

	return value.Int, nil

}

func (value *Value) AsBytes() ([]byte, error) {

	if value == nil || value.Kind != KindString {
		return nil, errors.New("bencode: value is not a string")
	}

	return value.Bytes, nil

}

func (value *Value) AsString() (string, error) {

	bytes, err := value.AsBytes()

	if err != nil {
		return "", err
	}

	return string(bytes), nil

}

func (value *Value) AsList() ([]*Value, error) {

	if value == nil || value.Kind != KindList {
		return nil, errors.New("bencode: value is not a list")
	}

	return value.List, nil

}

func (value *Value) AsDict() (map[string]*Value, error) {

	if value == nil || value.Kind != KindDictionary {
		return nil, errors.New("bencode: value is not a dictionary")
	}

	return value.Dict, nil

}

func Decode(data []byte) (*Value, error) {

	return DecodeWithDepth(data, DefaultMaxDepth)

}

func DecodeWithDepth(data []byte, maxDepth int) (*Value, error) {

	if maxDepth <= 0 {
		maxDepth = DefaultMaxDepth
	}

	if len(data) == 0 {
		return nil, io.ErrUnexpectedEOF
	}

	decoder := &decoder{data: data, maxDepth: maxDepth}
	value, err := decoder.parseValue(0)

	if err != nil {
		return nil, err
	}

	if decoder.pos != len(data) {
		return nil, fmt.Errorf("bencode: trailing data at offset %d", decoder.pos)
	}

	return value, nil

}

func DecodePrefix(data []byte) (*Value, int, error) {

	return DecodePrefixWithDepth(data, DefaultMaxDepth)

}

func DecodePrefixWithDepth(data []byte, maxDepth int) (*Value, int, error) {

	if maxDepth <= 0 {
		maxDepth = DefaultMaxDepth
	}

	if len(data) == 0 {
		return nil, 0, io.ErrUnexpectedEOF
	}

	decoder := &decoder{data: data, maxDepth: maxDepth}
	value, err := decoder.parseValue(0)

	if err != nil {
		return nil, 0, err
	}

	return value, decoder.pos, nil

}

func DecodeReader(reader io.Reader, limit int64) (*Value, error) {

	if limit <= 0 {
		limit = DefaultMaxSize
	}

	data, err := io.ReadAll(io.LimitReader(reader, limit+1))

	if err != nil {
		return nil, err
	}

	if int64(len(data)) > limit {
		return nil, fmt.Errorf("bencode: input exceeds %d bytes", limit)
	}

	return Decode(data)

}

type decoder struct {
	data     []byte
	pos      int
	maxDepth int
}

func (decoder *decoder) parseValue(depth int) (*Value, error) {

	if depth > decoder.maxDepth {
		return nil, fmt.Errorf("bencode: maximum nesting depth of %d exceeded", decoder.maxDepth)
	}

	if decoder.pos >= len(decoder.data) {
		return nil, io.ErrUnexpectedEOF
	}

	start := decoder.pos

	switch decoder.data[decoder.pos] {

	case 'i':
		return decoder.parseInteger(start)
	case 'l':
		return decoder.parseList(start, depth)
	case 'd':
		return decoder.parseDict(start, depth)
	default:
		if decoder.data[decoder.pos] >= '0' && decoder.data[decoder.pos] <= '9' {
			return decoder.parseString(start)
		}
		return nil, fmt.Errorf("bencode: invalid type byte %q at offset %d", decoder.data[decoder.pos], decoder.pos)

	}

}

func (decoder *decoder) parseInteger(start int) (*Value, error) {

	decoder.pos++ // i

	if decoder.pos >= len(decoder.data) {
		return nil, io.ErrUnexpectedEOF
	}

	negative := false

	if decoder.data[decoder.pos] == '-' {
		negative = true
		decoder.pos++
	}

	if decoder.pos >= len(decoder.data) {
		return nil, io.ErrUnexpectedEOF
	}

	digitsStart := decoder.pos

	if decoder.data[decoder.pos] == '0' {

		decoder.pos++

		if negative {
			return nil, fmt.Errorf("bencode: invalid negative zero at offset %d", start)
		}

		if decoder.pos >= len(decoder.data) || decoder.data[decoder.pos] != 'e' {
			return nil, fmt.Errorf("bencode: invalid integer at offset %d", start)
		}

	} else if decoder.data[decoder.pos] >= '1' && decoder.data[decoder.pos] <= '9' {

		for decoder.pos < len(decoder.data) && decoder.data[decoder.pos] >= '0' && decoder.data[decoder.pos] <= '9' {
			decoder.pos++
		}

		if decoder.pos >= len(decoder.data) || decoder.data[decoder.pos] != 'e' {
			return nil, fmt.Errorf("bencode: invalid integer at offset %d", start)
		}

	} else {

		return nil, fmt.Errorf("bencode: invalid integer at offset %d", start)

	}

	digitsEnd := decoder.pos
	digitCount := digitsEnd - digitsStart

	if negative {
		digitCount++
	}

	if digitCount > MaxIntegerDigits {
		return nil, fmt.Errorf("bencode: integer exceeds %d digits at offset %d", MaxIntegerDigits, start)
	}

	raw := string(decoder.data[digitsStart:digitsEnd])

	if negative {
		raw = "-" + raw
	}

	value, err := strconv.ParseInt(raw, 10, 64)

	if err != nil {
		return nil, fmt.Errorf("bencode: invalid integer %q at offset %d", raw, start)
	}

	decoder.pos++ // e

	return &Value{Kind: KindInteger, Int: value, Raw: decoder.data[start:decoder.pos]}, nil

}

func (decoder *decoder) parseString(start int) (*Value, error) {

	lengthStart := decoder.pos

	for decoder.pos < len(decoder.data) && decoder.data[decoder.pos] >= '0' && decoder.data[decoder.pos] <= '9' {
		decoder.pos++
	}

	if decoder.pos >= len(decoder.data) {
		return nil, io.ErrUnexpectedEOF
	}

	if decoder.data[decoder.pos] != ':' {
		return nil, fmt.Errorf("bencode: invalid string length at offset %d", start)
	}

	if decoder.pos == lengthStart {
		return nil, fmt.Errorf("bencode: empty string length at offset %d", start)
	}

	if decoder.pos-lengthStart > 1 && decoder.data[lengthStart] == '0' {
		return nil, fmt.Errorf("bencode: leading zero in string length at offset %d", start)
	}

	lengthText := string(decoder.data[lengthStart:decoder.pos])
	length, err := strconv.ParseInt(lengthText, 10, 64)

	if err != nil || length < 0 {
		return nil, fmt.Errorf("bencode: invalid string length %q at offset %d", lengthText, start)
	}

	if length > MaxStringLength {
		return nil, fmt.Errorf("bencode: string length exceeds %d bytes at offset %d", MaxStringLength, start)
	}

	decoder.pos++ // :

	if length > int64(len(decoder.data)-decoder.pos) {
		return nil, io.ErrUnexpectedEOF
	}

	bytesStart := decoder.pos
	decoder.pos += int(length)

	return &Value{Kind: KindString, Bytes: decoder.data[bytesStart:decoder.pos], Raw: decoder.data[start:decoder.pos]}, nil

}

func (decoder *decoder) parseList(start int, depth int) (*Value, error) {

	decoder.pos++ // l

	values := make([]*Value, 0)

	for {

		if decoder.pos >= len(decoder.data) {
			return nil, io.ErrUnexpectedEOF
		}

		if decoder.data[decoder.pos] == 'e' {
			decoder.pos++
			break
		}

		value, err := decoder.parseValue(depth + 1)

		if err != nil {
			return nil, err
		}

		values = append(values, value)

	}

	return &Value{Kind: KindList, List: values, Raw: decoder.data[start:decoder.pos]}, nil

}

func (decoder *decoder) parseDict(start int, depth int) (*Value, error) {

	decoder.pos++ // d

	values := make(map[string]*Value)

	for {

		if decoder.pos >= len(decoder.data) {
			return nil, io.ErrUnexpectedEOF
		}

		if decoder.data[decoder.pos] == 'e' {
			decoder.pos++
			break
		}

		keyValue, err := decoder.parseValue(depth + 1)

		if err != nil {
			return nil, err
		}

		if keyValue.Kind != KindString {
			return nil, fmt.Errorf("bencode: dictionary key at offset %d is not a string", decoder.pos)
		}

		key := string(keyValue.Bytes)

		if _, exists := values[key]; exists {
			return nil, fmt.Errorf("bencode: duplicate dictionary key %q at offset %d", key, decoder.pos)
		}

		value, err := decoder.parseValue(depth + 1)

		if err != nil {
			return nil, err
		}

		values[key] = value

	}

	return &Value{Kind: KindDictionary, Dict: values, Raw: decoder.data[start:decoder.pos]}, nil

}

func (value *Value) Encode() ([]byte, error) {

	var buffer bytes.Buffer

	if err := value.EncodeTo(&buffer); err != nil {
		return nil, err
	}

	return buffer.Bytes(), nil

}

func (value *Value) EncodeTo(writer io.Writer) error {

	if value == nil {
		return errors.New("bencode: cannot encode nil value")
	}

	if value.Raw != nil {
		_, err := writer.Write(value.Raw)
		return err
	}

	switch value.Kind {

	case KindInteger:
		_, err := io.WriteString(writer, "i"+strconv.FormatInt(value.Int, 10)+"e")
		return err

	case KindString:
		if _, err := io.WriteString(writer, strconv.Itoa(len(value.Bytes))+":"); err != nil {
			return err
		}
		_, err := writer.Write(value.Bytes)
		return err

	case KindList:
		if _, err := io.WriteString(writer, "l"); err != nil {
			return err
		}
		for _, child := range value.List {
			if err := child.EncodeTo(writer); err != nil {
				return err
			}
		}
		_, err := io.WriteString(writer, "e")
		return err

	case KindDictionary:
		keys := make([]string, 0, len(value.Dict))
		for key := range value.Dict {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if _, err := io.WriteString(writer, "d"); err != nil {
			return err
		}
		for _, key := range keys {
			child := value.Dict[key]
			if child == nil {
				return fmt.Errorf("bencode: nil dictionary value for key %q", key)
			}
			if _, err := io.WriteString(writer, strconv.Itoa(len(key))+":"+key); err != nil {
				return err
			}
			if err := child.EncodeTo(writer); err != nil {
				return err
			}
		}
		_, err := io.WriteString(writer, "e")
		return err

	default:
		return fmt.Errorf("bencode: unknown value kind %d", value.Kind)

	}

}
