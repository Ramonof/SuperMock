package rest

import (
	"errors"
	"regexp"
	"strings"
)

type templateLoop struct {
	body, fallback []templatePart
	context        *templatePart
}

type templateParser struct {
	source    string
	contract  bool
	count     int
	nesting   int
	scopes    []loopBinding
	variables map[string]bool
}

func parseRequestTemplate(source string) ([]templatePart, error) {
	return compileTemplate(source, false, nil)
}

func compileTemplate(source string, contract bool, requestVariables map[string]boundVariable) ([]templatePart, error) {
	if len(source) > maxTemplateOutput {
		return nil, errors.New("response template exceeds 4 MiB")
	}
	p := templateParser{source: source, contract: contract}
	if len(requestVariables) != 0 {
		p.variables = make(map[string]bool, len(requestVariables))
		for name := range requestVariables {
			p.variables[name] = true
		}
	}
	parts, stop, err := p.sequence()
	if stop != "" {
		return nil, errors.New("unexpected template block delimiter")
	}
	return parts, err
}

// A declared name can also be a helper name. Only a bare reference reads the variable.
func (p *templateParser) bareVariable(source, close string) (string, string, bool) {
	if len(p.variables) == 0 {
		return "", "", false
	}
	source = strings.TrimLeft(source, " \t\r\n")
	end := strings.IndexAny(source, " \t\r\n}")
	if end < 0 || !p.variables[source[:end]] {
		return "", "", false
	}
	tail, ok := strings.CutPrefix(strings.TrimLeft(source[end:], " \t\r\n"), close)
	return source[:end], tail, ok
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
		if kind, args := conditionalStart(tail, "#"); kind != "" && !raw {
			if err := p.parseConditional(kind, args, &part); err != nil {
				return nil, "", err
			}
		} else if afterElse, ok := cutTemplateWord(tail, "else"); ok && !raw && !strings.HasPrefix(afterElse, "}}") {
			kind, args := conditionalStart(afterElse, "")
			if kind == "" {
				return nil, "", errors.New("invalid else condition")
			}
			if literal != "" {
				parts = append(parts, templatePart{literal: literal})
			}
			p.source = args
			return parts, "else " + kind, nil
		} else if args, ok := cutTemplateWord(tail, "#each"); ok && !raw {
			if err := p.parseLoop("each", args, &part); err != nil {
				return nil, "", err
			}
		} else if args, ok := cutTemplateWord(tail, "#with"); ok && !raw {
			if err := p.parseLoop("with", args, &part); err != nil {
				return nil, "", err
			}
		} else if args, ok := cutTemplateWord(tail, "#arrayJoin"); ok && !raw {
			if err := p.parseLoop("arrayJoin", args, &part); err != nil {
				return nil, "", err
			}
		} else if name, args := textBlockStart(tail); name != "" && !raw {
			if err := p.parseTextBlock(name, args, &part); err != nil {
				return nil, "", err
			}
		} else if name, rest, ok := p.bareVariable(tail, close); ok {
			p.source = rest
			if err := p.field(name, &part); err != nil {
				return nil, "", err
			}
		} else if name, args := calendarStart(tail); name != "" {
			call, rest, err := p.parseCalendar(name, args, close, 0)
			if err != nil {
				return nil, "", err
			}
			part.field, part.calendar, p.source = name, call, rest
		} else if name, args := templateHelperStart(tail); name != "" {
			call, rest, err := p.parseTemplateHelper(name, args, close, 0)
			if err != nil {
				return nil, "", err
			}
			part.field, part.helper, p.source = name, call, rest
			if name == "jwks" || name == "formatXml" || name == "formatJson" || name == "toJson" || name == "jsonSort" || name == "jsonRemove" || isJSONEditBlock(name) {
				part.raw = true
			}
		} else if op, args := predicateStart(tail); op != "" {
			expr, rest, err := p.parsePredicate(op, args, close, 0)
			if err != nil {
				return nil, "", err
			}
			part.field, part.operands = op, expr.operands
			p.source = rest
		} else if rest, ok, err := p.parseBodyPath(tail, close, &part, 0); ok {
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
			if !raw && (expr == "else" || strings.HasPrefix(expr, "/")) {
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

type loopBinding struct {
	value, key string
	json       bool
	with       bool
}

var loopAlias = regexp.MustCompile(`(?:^|[[:space:]]+)as[[:space:]]+\|([A-Za-z_][A-Za-z0-9_-]*)(?:[[:space:]]+([A-Za-z_][A-Za-z0-9_-]*))?\|$`)

func (p *templateParser) parseLoop(kind, args string, part *templatePart) error {
	if p.nesting >= 32 {
		return errors.New("template blocks exceed nesting limit")
	}
	p.nesting++
	defer func() { p.nesting-- }()
	part.loop = &templateLoop{}
	if kind == "with" {
		context, tail, err := p.operand(args, 0)
		if err != nil {
			return err
		}
		before, rest, ok := strings.Cut(tail, "}}")
		if !ok {
			return errors.New("unclosed with expression")
		}
		binding := loopBinding{json: true, with: true}
		if alias := strings.TrimSpace(before); alias != "" {
			m := loopAlias.FindStringSubmatch(alias)
			if m == nil || m[0] != alias || m[2] != "" {
				return errors.New("with accepts one block alias")
			}
			binding.value = m[1]
		}
		part.loop.context = &context
		return p.loopBody(part.loop, kind, rest, binding)
	}
	if kind == "arrayJoin" {
		binding := loopBinding{json: true}
		call, rest, err := p.parseHelperArguments(kind, args, "}}", 0, &binding)
		if err != nil {
			return err
		}
		part.field, part.helper = kind, call
		return p.loopBody(part.loop, kind, rest, binding)
	}
	binding := loopBinding{}
	header := args
	if strings.HasPrefix(args, "(") {
		source, rest, err := p.operand(args, 0)
		if err != nil {
			return err
		}
		switch source.field {
		case "listState", "jsonPath", "xPath", "soapXPath", "pickRandom", "split", "array", "arrayAdd", "arrayRemove", "range", "formData", "val", "parseJson", "jsonSort":
			part.field, part.path, part.pathSource, part.pathDefault = source.field, source.path, source.pathSource, source.pathDefault
			part.pathExpr, part.xmlPath, part.helper = source.pathExpr, source.xmlPath, source.helper
		default:
			return errors.New("each requires a collection")
		}
		header = rest
	}
	options, rest, closed := strings.Cut(header, "}}")
	if !closed {
		return errors.New("unclosed each expression")
	}
	options = strings.TrimSpace(options)
	if m := loopAlias.FindStringSubmatchIndex(options); m != nil {
		binding.value = options[m[2]:m[3]]
		if m[4] >= 0 {
			binding.key = options[m[4]:m[5]]
		}
		options = strings.TrimSpace(options[:m[0]])
	}
	if part.field == "" {
		// Whole request collections are valid in each without becoming scalar expressions.
		root, key, _ := strings.Cut(options, ".")
		if key == "pathSegments" {
			key = "path"
		}
		if (root == "request" || root == "originalRequest") && (key == "query" || key == "cookies" || key == "headers" || key == "path") {
			part.field, part.key, part.collection = "requestCollection", key, true
		} else if options == "errors" && p.contract {
			part.field = "errors"
		} else if err := p.field(options, part); err != nil || (part.field != "jsonItem" && part.field != "variable" && part.field != "parts" && part.field != "csvRows" && !part.collection) {
			return errors.New("each requires a collection")
		}
	} else if options != "" {
		return errors.New("invalid each block parameter")
	}
	binding.json = part.field == "csvRows" || part.field == "parts" || part.field == "variable" || part.field == "jsonPath" || part.field == "jsonItem" || part.helper != nil || part.collection
	if binding.key != "" && (!binding.json || binding.key == binding.value) {
		return errors.New("invalid each key parameter")
	}

	return p.loopBody(part.loop, kind, rest, binding)
}

func (p *templateParser) loopBody(loop *templateLoop, kind, rest string, binding loopBinding) error {
	p.source = rest
	p.scopes = append(p.scopes, binding)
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
	if stop != "/"+kind {
		return errors.New("missing /" + kind)
	}
	return nil
}

func (p *templateParser) field(expr string, part *templatePart) error {
	if tail, ok := strings.CutPrefix(expr, "originalRequest."); ok {
		expr = "request." + tail
	}
	if strings.HasPrefix(expr, "../") {
		scopes := p.scopes
		defer func() { p.scopes = scopes }()
		for strings.HasPrefix(expr, "../") {
			if len(p.scopes) == 0 {
				return errors.New("parent context outside template scope")
			}
			p.scopes = p.scopes[:len(p.scopes)-1]
			expr = strings.TrimPrefix(expr, "../")
		}
		err := p.field(expr, part)
		part.depth += len(scopes) - len(p.scopes)
		return err
	}
	if expr == "" {
		return errors.New("empty template expression")
	}
	if len(p.scopes) > 0 {
		if expr == "." {
			expr = "this"
		}
		switch expr {
		case "@index", "@first", "@last", "@key":
			for i := len(p.scopes) - 1; i >= 0; i-- {
				if !p.scopes[i].with {
					part.field, part.depth = expr, len(p.scopes)-1-i
					return nil
				}
			}
			return errors.New("iteration metadata requires an enclosing loop")
		}
		head, prop, _ := strings.Cut(expr, ".")
		depth := -1
		for i := len(p.scopes) - 1; i >= 0; i-- {
			if p.scopes[i].key != "" && p.scopes[i].key == head {
				if prop != "" {
					return errors.New("key has no properties")
				}
				part.field, part.depth = "loopKey", len(p.scopes)-1-i
				return nil
			}
			if p.scopes[i].value != "" && p.scopes[i].value == head {
				depth = len(p.scopes) - 1 - i
				break
			}
		}
		if depth == -1 && !p.variables[head] {
			switch head {
			case "this":
				depth = 0
			default:
				if p.scopes[len(p.scopes)-1].json && head != "request" && head != "data" && !(p.contract && (head == "message" || head == "response" || head == "errors")) {
					depth, prop = 0, expr
				} else if head == "name" || head == "text" || head == "attributes" {
					depth, prop = 0, expr
				}
			}
		}
		if depth >= 0 {
			part.depth = depth
			if p.scopes[len(p.scopes)-1-depth].json {
				part.field = "jsonItem"
				var err error
				part.properties, err = parseJSONProperties(prop)
				return err
			}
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
	if head, path, _ := strings.Cut(expr, "."); p.variables[head] {
		part.field, part.key = "variable", head
		var err error
		part.properties, err = parseJSONProperties(path)
		return err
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
