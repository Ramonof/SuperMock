package rest

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"unicode/utf8"
)

// One buffered body can serve multiple candidate stubs. Compute only
// the representations requested by their filters, at most once each.
type csvRequestBody struct {
	raw           []byte
	text, encoded string
	validText     bool
	prepared      csvBodyFields
}

type csvBodyFields uint8

const (
	csvTextBody csvBodyFields = 1 << iota
	csvBase64Body
	csvJSONBody
)

func csvFieldBody(ref *templatePart) csvBodyFields {
	if ref != nil {
		switch ref.field {
		case "body":
			return csvTextBody
		case "bodyAsBase64":
			return csvBase64Body
		case "dataJSONPath":
			return csvJSONBody
		}
	}
	return 0
}

func (term *csvArithmetic) bodyFields() csvBodyFields {
	if term == nil {
		return 0
	}
	fields := csvFieldBody(term.ref) | term.left.bodyFields() | term.right.bodyFields()
	for _, arg := range term.textArgs {
		fields |= arg.bodyFields()
	}
	for _, arg := range term.args {
		fields |= arg.bodyFields()
	}
	return fields
}

func (p *csvPredicate) bodyFields() csvBodyFields {
	if p == nil {
		return 0
	}
	fields := p.columnText.bodyFields() | p.valueText.bodyFields() | p.patternText.bodyFields()
	fields |= csvFieldBody(p.ref) | p.arithmetic.bodyFields() | p.rhs.bodyFields() | p.left.bodyFields() | p.right.bodyFields()
	for _, part := range p.parts {
		fields |= csvFieldBody(part.ref)
	}
	for i := range p.list {
		fields |= p.list[i].bodyFields()
	}
	return fields
}

func (f csvFilter) prepareRequest(meta *requestMetadata, r *http.Request) error {
	fields := f.bodyFields()
	if fields == 0 {
		return nil
	}
	if meta.dataBody == nil {
		var data []byte
		if r.Body != nil && r.Body != http.NoBody {
			var err error
			data, err = peekRequestBody(r, 1<<20)
			if err != nil {
				return err
			}
		}
		meta.dataBody = &csvRequestBody{raw: data}
	}
	return meta.prepareDataBody(fields)
}

func (m *requestMetadata) prepareDataBody(fields csvBodyFields) error {
	b := m.dataBody
	fields &^= b.prepared
	if fields&csvTextBody != 0 {
		// SQL text parameters must not contain NUL or malformed UTF-8.
		b.validText = utf8.Valid(b.raw) && bytes.IndexByte(b.raw, 0) < 0
		if b.validText {
			b.text = string(b.raw)
		}
	}
	if fields&csvBase64Body != 0 {
		b.encoded = base64.StdEncoding.EncodeToString(b.raw)
	}
	if fields&csvJSONBody != 0 {
		m.dataJSON = new(templateJSONDocument)
		if err := m.dataJSON.parse(string(b.raw)); err != nil {
			return err
		}
	}
	b.prepared |= fields
	return nil
}
