package rest

import (
	"errors"
	"net/url"
	"strings"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/ianaindex"
)

func urlFormLiteral(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '*'
}

func templateURL(input, charset string, decode bool, limit int) (string, error) {
	codec, err := urlCharset(charset)
	if err != nil {
		return "", err
	}
	return transformURL(input, codec, decode, limit)
}

func urlCharset(charset string) (encoding.Encoding, error) {
	var codec encoding.Encoding
	if !strings.EqualFold(charset, "UTF-8") && !strings.EqualFold(charset, "UTF8") {
		var err error
		codec, err = ianaindex.IANA.Encoding(charset)
		if err != nil || codec == nil {
			return nil, errors.New("unknown URL character encoding")
		}
	}
	return codec, nil
}

func transformURL(input string, codec encoding.Encoding, decode bool, limit int) (string, error) {
	var out strings.Builder
	const hex = "0123456789ABCDEF"
	for len(input) > 0 {
		c := input[0]
		if decode && c == '%' {
			// A multi-byte character can span several consecutive percent escapes.
			n := 0
			for n < len(input) && input[n] == '%' {
				if len(input)-n < 3 {
					return "", errors.New("incomplete percent escape")
				}
				n += 3
			}
			raw, err := url.QueryUnescape(input[:n])
			if err != nil {
				return "", err
			}
			if codec != nil {
				raw, err = codec.NewDecoder().String(raw)
			} else {
				raw = strings.ToValidUTF8(raw, "\uFFFD")
			}
			if err != nil {
				return "", err
			}
			if len(raw) > limit-out.Len() {
				return "", errors.New("decoded URL exceeds size limit")
			}
			out.WriteString(raw)
			input = input[n:]
		} else if decode || c == ' ' || urlFormLiteral(c) {
			if out.Len() >= limit {
				return "", errors.New("URL value exceeds size limit")
			}
			if decode && c == '+' {
				c = ' '
			} else if !decode && c == ' ' {
				c = '+'
			}
			out.WriteByte(c)
			input = input[1:]
		} else {
			n := 1
			for n < len(input) && input[n] != ' ' && !urlFormLiteral(input[n]) {
				n++
			}
			raw := input[:n]
			if codec != nil {
				var err error
				raw, err = codec.NewEncoder().String(raw)
				if err != nil {
					return "", err
				}
			}
			if len(raw) > (limit-out.Len())/3 {
				return "", errors.New("encoded URL exceeds size limit")
			}
			for i := 0; i < len(raw); i++ {
				out.WriteByte('%')
				out.WriteByte(hex[raw[i]>>4])
				out.WriteByte(hex[raw[i]&15])
			}
			input = input[n:]
		}
	}
	return out.String(), nil
}
