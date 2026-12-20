package models

import (
	"errors"
	"regexp"
	"strings"

	"SuperStub/internal/wireregex"

	"github.com/antchfx/xmlquery"
)

// A nil expression is the ignore marker and also permits a missing value.
type xmlMarker struct{ expression func(string) bool }

var xmlNumber = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func (p *xmlBodyPattern) compileMarkers() error {
	open, close := p.options.Opening, p.options.Closing
	if open == "" {
		open = `\$\{`
	}
	if close == "" {
		close = `\}`
	}
	start, err := regexp.Compile(open)
	if err != nil {
		return err
	}
	if _, err := regexp.Compile(close); err != nil {
		return err
	}
	token, err := regexp.Compile(`(?s)\A\s*(?:` + open + `)xmlunit\.(.*)(?:` + close + `)\s*\z`)
	if err != nil {
		return err
	}
	p.markers = make(map[string]xmlMarker)
	register := func(value string) error {
		if _, ok := p.markers[value]; ok {
			return nil
		}
		m := token.FindStringSubmatch(value)
		if m == nil {
			return nil
		}
		keyword := m[1+start.NumSubexp()]
		var matches func(string) bool
		switch {
		case keyword == "ignore":
		case keyword == "isNumber":
			matches = xmlNumber.MatchString
		case strings.HasPrefix(keyword, "matchesRegex(") && strings.HasSuffix(keyword, ")"):
			re, err := wireregex.CompileFull(keyword[len("matchesRegex(") : len(keyword)-1])
			if err != nil {
				return err
			}
			matches = re.MatchString
		default:
			return errors.New("unsupported XMLUnit placeholder")
		}
		p.markers[value] = xmlMarker{matches}
		return nil
	}
	var visit func(xmlValue) error
	visit = func(v xmlValue) error {
		for _, a := range v.attrs {
			if err := register(a); err != nil {
				return err
			}
		}
		if v.kind == xmlquery.TextNode {
			return register(v.text)
		}
		for _, child := range v.children {
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(p.expected)
}

func (p *xmlBodyPattern) acceptsValue(expected, actual string, present bool) bool {
	if m, ok := p.markers[expected]; ok {
		return m.expression == nil || (present && m.expression(actual))
	}
	return present && expected == actual
}

func (p *xmlBodyPattern) compare(expected, actual xmlValue) bool {
	if expected.kind != actual.kind {
		return false
	}
	if expected.kind == xmlquery.ProcessingInstruction {
		return (p.exempt["PROCESSING_INSTRUCTION_TARGET"] || expected.name == actual.name) &&
			(p.exempt["PROCESSING_INSTRUCTION_DATA"] || expected.text == actual.text)
	}
	if expected.name != actual.name {
		return false
	}
	if expected.kind == xmlquery.TextNode {
		return p.exempt["TEXT_VALUE"] || p.acceptsValue(expected.text, actual.text, true)
	}
	if expected.text != actual.text {
		return false
	}
	missing, extra := 0, 0
	for key, value := range expected.attrs {
		attr, present := actual.attrs[key]
		comparison := schemaLocationComparison(key)
		exempt := p.exempt[comparison]
		if comparison == "" {
			if !present && p.exempt["ATTR_NAME_LOOKUP"] {
				missing++
				continue
			}
			exempt = present && p.exempt["ATTR_VALUE"]
		}
		if !exempt && !p.acceptsValue(value, attr, present) {
			return false
		}
	}
	for key := range actual.attrs {
		if _, specified := expected.attrs[key]; !specified && schemaLocationComparison(key) == "" {
			if !p.exempt["ATTR_NAME_LOOKUP"] {
				return false
			}
			extra++
		}
	}
	if missing != extra && !p.exempt["ELEMENT_NUM_ATTRIBUTES"] {
		return false
	}
	if len(expected.children) == 1 && expected.children[0].kind == xmlquery.TextNode && len(actual.children) == 0 {
		if p.acceptsValue(expected.children[0].text, "", false) {
			return true
		}
	}
	if p.exempt["CHILD_LOOKUP"] {
		if len(expected.children) != len(actual.children) && !p.exempt["CHILD_NODELIST_LENGTH"] {
			return false
		}
		return p.comparePairedChildren(expected.children, actual.children)
	}
	// Without CHILD_LOOKUP, every child must still have a partner even
	// when the separate child count comparison was disabled.
	if len(expected.children) != len(actual.children) {
		return false
	}
	for i, child := range expected.children {
		if !p.compare(child, actual.children[i]) {
			return false
		}
	}
	return true
}

// XMLUnit pairs nodes of the same type in order. CDATA and ordinary text
// are coalesced when parsing, so NODE_TYPE adds no further distinction.
// Skipping lookup allows unmatched nodes but never skips a paired value.
func (p *xmlBodyPattern) comparePairedChildren(expected, actual []xmlValue) bool {
	next := map[xmlquery.NodeType]int{}
	for _, child := range expected {
		i := next[child.kind]
		for i < len(actual) && actual[i].kind != child.kind {
			i++
		}
		if i < len(actual) {
			if !p.compare(child, actual[i]) {
				return false
			}
			i++
		}
		next[child.kind] = i
	}
	return true
}
