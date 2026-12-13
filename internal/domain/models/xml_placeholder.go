package models

import (
	"errors"
	"regexp"
	"strings"

	"github.com/antchfx/xmlquery"
)

// A nil expression is the ignore marker and also permits a missing value.
type xmlMarker struct{ expression *regexp.Regexp }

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
		var re *regexp.Regexp
		switch {
		case keyword == "ignore":
		case keyword == "isNumber":
			re = xmlNumber
		case strings.HasPrefix(keyword, "matchesRegex(") && strings.HasSuffix(keyword, ")"):
			re, err = compileFullValuePattern(keyword[len("matchesRegex(") : len(keyword)-1])
			if err != nil {
				return err
			}
		default:
			return errors.New("unsupported XMLUnit placeholder")
		}
		p.markers[value] = xmlMarker{re}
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
		return m.expression == nil || (present && matchesFullValue(m.expression, actual))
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
		return p.acceptsValue(expected.children[0].text, "", false)
	}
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
