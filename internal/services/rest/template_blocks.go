package rest

import (
	"errors"
	"regexp"
	"strings"
)

type templateLoop struct {
	body, fallback []templatePart
}

type templateParser struct {
	source   string
	contract bool
	count    int
	nesting  int
	scopes   []string
}

func parseRequestTemplate(source string) ([]templatePart, error) {
	return compileTemplate(source, false)
}

func compileTemplate(source string, contract bool) ([]templatePart, error) {
	if len(source) > maxTemplateOutput {
		return nil, errors.New("response template exceeds 4 MiB")
	}
	p := templateParser{source: source, contract: contract}
	parts, stop, err := p.sequence()
	if stop != "" {
		return nil, errors.New("unexpected template block delimiter")
	}
	return parts, err
}

func (p *templateParser) sequence() ([]templatePart, string, error) {
	var parts []templatePart
	for p.source != "" {
		literal, tail, found := strings.Cut(p.source, "{{")
		if !found {
			parts = append(parts, templatePart{literal: literal})
			p.source = ""
			break
		}
		p.count++
		if p.count > 4096 {
			return nil, "", errors.New("too many template expressions")
		}
		tail, raw := strings.CutPrefix(tail, "{")
		close := "}}"
		if raw {
			close = "}}}"
		}
		part := templatePart{literal: literal, raw: raw}
		if kind, args := conditionalStart(tail); kind != "" && !raw {
			if err := p.parseConditional(kind, args, &part); err != nil {
				return nil, "", err
			}
		} else if afterElse, ok := cutTemplateWord(tail, "else"); ok && !raw && strings.HasPrefix(afterElse, "if") {
			args, valid := cutTemplateWord(afterElse, "if")
			if !valid {
				return nil, "", errors.New("invalid else if")
			}
			if literal != "" {
				parts = append(parts, templatePart{literal: literal})
			}
			p.source = args
			return parts, "else if", nil
		} else if args, ok := cutTemplateWord(tail, "#each"); ok && !raw {
			if err := p.parseLoop(args, &part); err != nil {
				return nil, "", err
			}
		} else if rest, ok, err := parseBodyPath(tail, close, &part); ok {
			if err != nil {
				return nil, "", err
			}
			p.source = rest
		} else {
			expr, rest, closed := strings.Cut(tail, close)
			if !closed {
				return nil, "", errors.New("unclosed template expression")
			}
			p.source = rest
			expr = strings.TrimSpace(expr)
			if !raw && (expr == "/each" || expr == "/if" || expr == "/unless" || expr == "else") {
				if literal != "" {
					parts = append(parts, templatePart{literal: literal})
				}
				return parts, expr, nil
			}
			if err := p.field(expr, &part); err != nil {
				return nil, "", err
			}
		}
		parts = append(parts, part)
	}
	return parts, "", nil
}

var loopAlias = regexp.MustCompile(`^as[[:space:]]+\|([A-Za-z_][A-Za-z0-9_-]*)\|$`)

func (p *templateParser) parseLoop(args string, part *templatePart) error {
	if p.nesting >= 32 {
		return errors.New("template blocks exceed nesting limit")
	}
	p.nesting++
	defer func() { p.nesting-- }()
	loop := &templateLoop{}
	part.loop = loop
	var alias string
	header := args
	if sub, ok := strings.CutPrefix(args, "("); ok {
		rest, found, err := parseBodyPath(sub, ")", part)
		if err != nil {
			return err
		}
		if !found || part.xmlPath == nil {
			return errors.New("each requires an XPath collection")
		}
		header = rest
	} else if p.contract {
		part.field = "errors"
	} else {
		return errors.New("each requires an XPath collection")
	}
	options, rest, closed := strings.Cut(header, "}}")
	if !closed {
		return errors.New("unclosed each expression")
	}
	options = strings.TrimSpace(options)
	if part.field == "errors" {
		if options != "errors" {
			return errors.New("invalid error collection")
		}
		alias = "#errors"
	} else if options != "" {
		m := loopAlias.FindStringSubmatch(options)
		if m == nil {
			return errors.New("invalid each block parameter")
		}
		alias = m[1]
	}
	p.source = rest
	p.scopes = append(p.scopes, alias)
	body, stop, err := p.sequence()
	p.scopes = p.scopes[:len(p.scopes)-1]
	if err != nil {
		return err
	}
	loop.body = body
	if stop == "else" {
		loop.fallback, stop, err = p.sequence()
		if err != nil {
			return err
		}
	}
	if stop != "/each" {
		return errors.New("missing /each")
	}
	return nil
}

func (p *templateParser) field(expr string, part *templatePart) error {
	if expr == "" {
		return errors.New("empty template expression")
	}
	if len(p.scopes) > 0 {
		switch expr {
		case "@index", "@first", "@last":
			part.field = expr
			return nil
		}
		head, prop, _ := strings.Cut(expr, ".")
		depth := -1
		for i := len(p.scopes) - 1; i >= 0; i-- {
			if p.scopes[i] == head {
				depth = len(p.scopes) - 1 - i
				break
			}
		}
		if depth == -1 {
			switch head {
			case "this":
				depth = 0
			case "name", "text", "attributes":
				depth, prop = 0, expr
			}
		}
		if depth >= 0 {
			part.depth = depth
			switch prop {
			case "":
				part.field = "item"
			case "name", "text":
				part.field = prop
			default:
				key, ok := strings.CutPrefix(prop, "attributes.")
				if !ok || key == "" {
					return errors.New("unknown XML node property")
				}
				part.field, part.key = "attribute", key
			}
			return nil
		}
	}
	if p.contract {
		switch expr {
		case "message", "response.status", "errors":
			part.field = expr
			return nil
		}
	}
	return part.parseTemplateField(expr)
}
