package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"SuperStub/internal/uripath"
)

const maxExamplePath = 64 << 10

var errExamplePathSize = errors.New("expanded example path exceeds 64 KiB")

func serializePathParameter(p *importParameter, raw json.RawMessage) (string, error) {
	v, err := readParameterValue(raw)
	if err != nil {
		return "", err
	}
	if len(p.Name) > maxExamplePath {
		return "", errExamplePathSize
	}
	name := uripath.EncodeComponent(p.Name)
	explode := p.Explode != nil && *p.Explode
	prefix, sep := "", ","
	switch p.Style {
	case "", "simple":
	case "label":
		prefix = "."
		if explode {
			sep = "."
		}
	case "matrix":
		prefix = ";" + name
	default:
		return "", fmt.Errorf("unsupported path parameter style %q", p.Style)
	}
	if v.kind != 's' && len(v.items) == 0 {
		return "", errors.New("an empty collection has no path expansion")
	}
	matrix := p.Style == "matrix"
	var b strings.Builder
	if !matrix || !explode || v.kind == 's' {
		b.WriteString(prefix)
	}
	for i := 0; i < len(v.items); i++ {
		item := v.items[i]
		if len(item) > maxExamplePath {
			return "", errExamplePathSize
		}
		switch {
		case matrix && explode && v.kind != 's':
			b.WriteByte(';')
			key := name
			if v.kind == '{' {
				key = uripath.EncodeComponent(item)
				i++
				item = v.items[i]
				if len(item) > maxExamplePath {
					return "", errExamplePathSize
				}
			}
			b.WriteString(key)
			if item != "" {
				b.WriteByte('=')
			}
		case explode && v.kind == '{' && i%2 == 1:
			b.WriteByte('=')
		case i > 0:
			b.WriteString(sep)
		case matrix && (item != "" || len(v.items) > 1):
			b.WriteByte('=')
		}
		b.WriteString(uripath.EncodeComponent(item))
		if b.Len() > maxExamplePath {
			return "", errExamplePathSize
		}
	}
	return b.String(), nil
}
