package rest

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
)

type templateRenderer struct {
	request           requestMetadata
	rows              models.CSVTable
	contract          *errorTemplate
	readBody          func() ([]byte, error)
	body, encoded     string
	bodyRead          bool
	document          templateJSONDocument
	xmlDoc            models.XMLTemplateDocument
	iterations, steps int
	loopNodes         map[*templateLoop][]models.XMLTemplateNode
	pathConditions    map[*templatePart]bool
}

type loopItem struct {
	node         models.XMLTemplateNode
	detail       *string
	index, count int
}

func (r *templateRenderer) render(source string, limit int) (string, error) {
	parts, err := compileTemplate(source, r.contract != nil)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	r.loopNodes = nil
	r.pathConditions = nil
	if err := r.write(&out, parts, nil, limit); err != nil {
		return "", err
	}
	return out.String(), nil
}

func (r *templateRenderer) loadBody() error {
	if !r.bodyRead {
		data, err := r.readBody()
		if err != nil {
			return err
		}
		r.body, r.bodyRead = string(data), true
	}
	return nil
}

func (r *templateRenderer) write(out *strings.Builder, parts []templatePart, scope []loopItem, limit int) error {
	for _, p := range parts {
		if len(scope) > 0 {
			if err := r.loopStep(); err != nil {
				return err
			}
		}
		if len(p.literal) > limit-out.Len() {
			return errors.New("rendered template exceeds size limit")
		}
		out.WriteString(p.literal)
		if p.branches != nil {
			if err := r.writeConditional(out, p.branches, scope, limit); err != nil {
				return err
			}
			continue
		}
		if p.loop != nil {
			if err := r.each(out, p, scope, limit); err != nil {
				return err
			}
			continue
		}
		if p.field == "" {
			continue
		}
		value, err := r.value(p, scope, limit-out.Len())
		if err != nil {
			return err
		}
		if len(value) > limit-out.Len() {
			return errors.New("rendered template exceeds size limit")
		}
		if !p.raw && (r.contract == nil || !r.contract.json) {
			value = html.EscapeString(value)
			if len(value) > limit-out.Len() {
				return errors.New("rendered template exceeds size limit")
			}
		}
		out.WriteString(value)
	}
	return nil
}

func (r *templateRenderer) loopStep() error {
	r.steps++
	if r.steps > 65536 {
		return errors.New("too many template loop expressions")
	}
	return nil
}

func (r *templateRenderer) each(out *strings.Builder, p templatePart, scope []loopItem, limit int) error {
	var nodes []models.XMLTemplateNode
	var count int
	if p.field == "errors" {
		count = len(r.contract.details)
	} else {
		if err := r.loadBody(); err != nil {
			return err
		}
		var cached bool
		nodes, cached = r.loopNodes[p.loop]
		if !cached {
			var err error
			nodes, err = r.xmlDoc.Nodes(r.body, p.xmlPath, p.field == "soapXPath", 4096-r.iterations)
			if err != nil {
				return err
			}
			// Nested loops select from the same request on every outer iteration.
			if len(scope) > 0 {
				if r.loopNodes == nil {
					r.loopNodes = make(map[*templateLoop][]models.XMLTemplateNode)
				}
				r.loopNodes[p.loop] = nodes
			}
		}
		count = len(nodes)
	}
	if count == 0 {
		return r.write(out, p.loop.fallback, scope, limit)
	}
	r.iterations += count
	if r.iterations > 4096 {
		return errors.New("too many template loop iterations")
	}
	for i := 0; i < count; i++ {
		item := loopItem{index: i, count: count}
		if p.field == "errors" {
			item.detail = &r.contract.details[i]
		} else {
			item.node = nodes[i]
		}
		if err := r.write(out, p.loop.body, append(scope, item), limit); err != nil {
			return err
		}
	}
	return nil
}

func (r *templateRenderer) value(p templatePart, scope []loopItem, limit int) (string, error) {
	switch p.field {
	case "item", "name", "text", "attribute", "@index", "@first", "@last":
		item := scope[len(scope)-1-p.depth]
		switch p.field {
		case "@index":
			return strconv.Itoa(item.index), nil
		case "@first":
			return strconv.FormatBool(item.index == 0), nil
		case "@last":
			return strconv.FormatBool(item.index+1 == item.count), nil
		case "name":
			return item.node.Name(), nil
		case "text":
			return item.node.Text(), nil
		case "attribute":
			return item.node.Attribute(p.key), nil
		}
		if item.detail != nil {
			return *item.detail, nil
		}
		return item.node.String(), nil
	case "errors":
		b, err := json.Marshal(r.contract.details)
		return string(b), err
	case "response.status":
		return strconv.Itoa(r.contract.status), nil
	case "message":
		return r.contract.message, nil
	case "csvRows", "csvCell":
		if r.contract != nil {
			return "", errors.New("no data source on validation errors")
		}
		return csvTemplateValue(r.rows, p, limit)
	case "body", "bodyAsBase64", "jsonPath", "xPath", "soapXPath":
		if err := r.loadBody(); err != nil {
			return "", err
		}
		switch p.field {
		case "jsonPath":
			return r.document.selectValue(r.body, p.path, limit)
		case "xPath", "soapXPath":
			return r.xmlDoc.Select(r.body, p.xmlPath, p.field == "soapXPath", limit)
		case "bodyAsBase64":
			if r.encoded == "" {
				r.encoded = base64.StdEncoding.EncodeToString([]byte(r.body))
			}
			return r.encoded, nil
		}
		return r.body, nil
	default:
		value, _ := r.request.lookup(p)
		return value, nil
	}
}
