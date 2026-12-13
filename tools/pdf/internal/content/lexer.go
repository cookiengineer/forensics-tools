package content

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// contentToken is a single token of a PDF content stream.
type contentToken struct {
	text    string
	operand bool
}

func joinTokens(tokens []contentToken, drop []bool) []byte {
	var b strings.Builder
	first := true
	for i, tok := range tokens {
		if i < len(drop) && drop[i] {
			continue
		}
		if !first {
			b.WriteByte('\n')
		}
		b.WriteString(tok.text)
		first = false
	}
	b.WriteByte('\n')
	return []byte(b.String())
}

func isPDFWhitespace(b byte) bool {
	switch b {
	case 0, 9, 10, 12, 13, 32:
		return true
	}
	return false
}

func isPDFDelimiter(b byte) bool {
	switch b {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func lexContent(data []byte) ([]contentToken, error) {
	tokens := make([]contentToken, 0, len(data)/8)
	for i := 0; i < len(data); {
		if isPDFWhitespace(data[i]) {
			i++
			continue
		}
		if data[i] == '%' {
			i = skipComment(data, i)
			continue
		}

		start := i
		switch data[i] {
		case '(':
			end, err := scanLiteralString(data, i)
			if err != nil {
				return nil, err
			}
			i = end
			tokens = append(tokens, contentToken{text: string(data[start:end]), operand: true})
		case '<':
			if i+1 < len(data) && data[i+1] == '<' {
				end, err := scanDictionary(data, i)
				if err != nil {
					return nil, err
				}
				i = end
			} else {
				end, err := scanHexString(data, i)
				if err != nil {
					return nil, err
				}
				i = end
			}
			tokens = append(tokens, contentToken{text: string(data[start:i]), operand: true})
		case '[':
			end, err := scanArray(data, i)
			if err != nil {
				return nil, err
			}
			i = end
			tokens = append(tokens, contentToken{text: string(data[start:i]), operand: true})
		case '/':
			i++
			for i < len(data) && !isPDFWhitespace(data[i]) && !isPDFDelimiter(data[i]) {
				i++
			}
			tokens = append(tokens, contentToken{text: string(data[start:i]), operand: true})
		case ']', '>', ')':
			// Stray delimiter. Keep it as an operand so it does not disturb
			// operator handling.
			i++
			tokens = append(tokens, contentToken{text: string(data[start:i]), operand: true})
		default:
			for i < len(data) && !isPDFWhitespace(data[i]) && !isPDFDelimiter(data[i]) {
				i++
			}
			if i == start {
				i++
				tokens = append(tokens, contentToken{text: string(data[start:i])})
				continue
			}
			word := string(data[start:i])
			if word == "BI" {
				if end, ok := scanInlineImage(data, start); ok {
					i = end
					tokens = append(tokens, contentToken{text: string(data[start:end])})
					continue
				}
			}
			tokens = append(tokens, contentToken{text: word, operand: isOperandWord(word)})
		}
	}
	return tokens, nil
}

func isOperandWord(word string) bool {
	switch word {
	case "true", "false", "null":
		return true
	}
	if _, err := strconv.ParseFloat(word, 64); err == nil {
		return true
	}
	return false
}

func skipComment(data []byte, i int) int {
	for i < len(data) && data[i] != '\n' && data[i] != '\r' {
		i++
	}
	return i
}

func scanLiteralString(data []byte, start int) (int, error) {
	depth := 1
	for i := start + 1; i < len(data); i++ {
		switch data[i] {
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1, nil
			}
		}
	}
	return 0, fmt.Errorf("unterminated literal string")
}

func scanHexString(data []byte, start int) (int, error) {
	for i := start + 1; i < len(data); i++ {
		if data[i] == '>' {
			return i + 1, nil
		}
	}
	return 0, fmt.Errorf("unterminated hex string")
}

func scanDictionary(data []byte, start int) (int, error) {
	depth := 1
	for i := start + 2; i < len(data); {
		switch data[i] {
		case '%':
			i = skipComment(data, i)
		case '(':
			end, err := scanLiteralString(data, i)
			if err != nil {
				return 0, err
			}
			i = end
		case '<':
			if i+1 < len(data) && data[i+1] == '<' {
				depth++
				i += 2
				continue
			}
			end, err := scanHexString(data, i)
			if err != nil {
				return 0, err
			}
			i = end
		case '>':
			if i+1 < len(data) && data[i+1] == '>' {
				depth--
				i += 2
				if depth == 0 {
					return i, nil
				}
				continue
			}
			i++
		default:
			i++
		}
	}
	return 0, fmt.Errorf("unterminated dictionary")
}

func scanArray(data []byte, start int) (int, error) {
	depth := 1
	for i := start + 1; i < len(data); {
		switch data[i] {
		case '%':
			i = skipComment(data, i)
		case '(':
			end, err := scanLiteralString(data, i)
			if err != nil {
				return 0, err
			}
			i = end
		case '<':
			if i+1 < len(data) && data[i+1] == '<' {
				end, err := scanDictionary(data, i)
				if err != nil {
					return 0, err
				}
				i = end
				continue
			}
			end, err := scanHexString(data, i)
			if err != nil {
				return 0, err
			}
			i = end
		case '[':
			depth++
			i++
		case ']':
			depth--
			i++
			if depth == 0 {
				return i, nil
			}
		default:
			i++
		}
	}
	return 0, fmt.Errorf("unterminated array")
}

func scanInlineImage(data []byte, start int) (int, bool) {
	for i := start + 2; i < len(data); {
		if isPDFWhitespace(data[i]) {
			i++
			continue
		}
		if data[i] == '%' {
			i = skipComment(data, i)
			continue
		}
		if i+1 < len(data) && data[i] == 'I' && data[i+1] == 'D' &&
			(i+2 == len(data) || isPDFWhitespace(data[i+2])) {
			j := i + 2
			for j < len(data) && isPDFWhitespace(data[j]) {
				j++
			}
			end, ok := scanInlineImageEnd(data, j)
			return end, ok
		}

		switch data[i] {
		case '(':
			end, err := scanLiteralString(data, i)
			if err != nil {
				return 0, false
			}
			i = end
		case '<':
			if i+1 < len(data) && data[i+1] == '<' {
				end, err := scanDictionary(data, i)
				if err != nil {
					return 0, false
				}
				i = end
				continue
			}
			end, err := scanHexString(data, i)
			if err != nil {
				return 0, false
			}
			i = end
		case '[':
			end, err := scanArray(data, i)
			if err != nil {
				return 0, false
			}
			i = end
		default:
			before := i
			for i < len(data) && !isPDFWhitespace(data[i]) && !isPDFDelimiter(data[i]) {
				i++
			}
			if i == before {
				i++
			}
		}
	}
	return 0, false
}

func scanInlineImageEnd(data []byte, start int) (int, bool) {
	for i := start; i+1 < len(data); i++ {
		if data[i] != 'E' || data[i+1] != 'I' {
			continue
		}
		if i > start && !isPDFWhitespace(data[i-1]) {
			continue
		}
		if i+2 < len(data) && !isPDFWhitespace(data[i+2]) && !isPDFDelimiter(data[i+2]) {
			continue
		}
		return i + 2, true
	}
	return 0, false
}

func lastOperandName(tokens []contentToken, operands []int) (string, bool) {
	if len(operands) == 0 {
		return "", false
	}
	text := tokens[operands[len(operands)-1]].text
	if !strings.HasPrefix(text, "/") {
		return "", false
	}
	name := strings.TrimPrefix(text, "/")
	if decoded, err := types.DecodeName(name); err == nil {
		return decoded, true
	}
	return name, true
}
