package rest

import (
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

type stringHelperSpec struct {
	minArgs, maxArgs int
	options          []string
	render           func(*templateRenderer, *templateHelperCall, []loopItem, any, int) (any, error)
}

func stringHelper(name string) (stringHelperSpec, bool) {
	switch name {
	case "wordWrap":
		return stringHelperSpec{2, 2, nil, (*templateRenderer).wordWrap}, true
	case "stripTags":
		return stringHelperSpec{1, 1, nil, (*templateRenderer).stripTags}, true
	case "slugify":
		return stringHelperSpec{1, 1, nil, (*templateRenderer).slugify}, true
	case "center", "ljust", "rjust":
		return stringHelperSpec{1, 1, []string{"size", "pad"}, (*templateRenderer).alignText}, true
	case "abbreviate":
		return stringHelperSpec{2, 2, nil, (*templateRenderer).abbreviate}, true
	case "cut":
		return stringHelperSpec{1, 2, nil, (*templateRenderer).cutText}, true
	case "replace":
		return stringHelperSpec{3, 3, nil, (*templateRenderer).literalReplace}, true
	case "yesno":
		return stringHelperSpec{1, 1, []string{"yes", "no", "maybe"}, (*templateRenderer).yesNo}, true
	case "defaultIfEmpty":
		return stringHelperSpec{1, 2, nil, (*templateRenderer).defaultIfEmpty}, true
	case "substring":
		return stringHelperSpec{2, 3, nil, (*templateRenderer).substring}, true
	}
	return stringHelperSpec{}, false
}

func (r *templateRenderer) stringIndex(part templatePart, scope []loopItem) (int, error) {
	text, err := r.textArgument(part, scope)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseInt(text, 10, 32)
	if err != nil {
		return 0, errors.New("expected a 32-bit integer")
	}
	return int(n), nil
}

func (s stringHelperSpec) evaluate(r *templateRenderer, call *templateHelperCall, scope []loopItem, limit int) (any, error) {
	part := call.args[0]
	var value any
	var err error
	if part.collection {
		text, present := r.request.lookup(part)
		if present {
			value = text
		}
	} else {
		value, err = r.operandValue(part, scope)
	}
	if err != nil {
		return nil, err
	}
	if call.name != "defaultIfEmpty" && call.name != "yesno" && call.name != "cut" && !jsonTruthy(value) {
		if len(call.args) > 1 {
			return r.textArgument(call.args[1], scope)
		}
		return nil, nil
	}
	if text, ok := value.(string); ok {
		r.steps += 1 + len(text)/1024
		if r.steps > 65536 {
			return nil, errors.New("string helper work limit exceeded")
		}
	}
	return s.render(r, call, scope, value, limit)
}
func (r *templateRenderer) substring(call *templateHelperCall, scope []loopItem, value any, _ int) (any, error) {
	text, err := jsonTemplateText(value)
	if err != nil {
		return nil, err
	}
	start, err := r.stringIndex(call.args[1], scope)
	if err != nil {
		return nil, err
	}
	units := utf16.Encode([]rune(text))
	end := len(units)
	if len(call.args) == 3 {
		end, err = r.stringIndex(call.args[2], scope)
		if err != nil {
			return nil, err
		}
	}
	if start < 0 || end < start || end > len(units) {
		return nil, errors.New("substring indices outside input")
	}
	return string(utf16.Decode(units[start:end])), nil
}

func (r *templateRenderer) defaultIfEmpty(call *templateHelperCall, scope []loopItem, value any, _ int) (any, error) {
	if jsonTruthy(value) {
		return jsonTemplateText(value)
	}
	if len(call.args) == 1 {
		return "", nil
	}
	if call.args[1].collection {
		return r.textArgument(call.args[1], scope)
	}
	return r.operandValue(call.args[1], scope)
}

func (r *templateRenderer) yesNo(call *templateHelperCall, scope []loopItem, value any, _ int) (any, error) {
	key := "maybe"
	if value != nil {
		flag, ok := value.(bool)
		if !ok {
			return nil, errors.New("yesno expects true, false or null")
		}
		if flag {
			key = "yes"
		} else {
			key = "no"
		}
	}
	if part, ok := call.options[key]; ok {
		if part.collection {
			return r.textArgument(part, scope)
		}
		return r.operandValue(part, scope)
	}
	return key, nil
}

func (r *templateRenderer) literalReplace(call *templateHelperCall, scope []loopItem, value any, limit int) (any, error) {
	text, err := jsonTemplateText(value)
	if err != nil {
		return nil, err
	}
	target, err := r.textArgument(call.args[1], scope)
	if err != nil {
		return nil, err
	}
	replacement, err := r.textArgument(call.args[2], scope)
	if err != nil {
		return nil, err
	}
	if target == replacement {
		return text, nil
	}
	count := strings.Count(text, target)
	base := len(text) - count*len(target)
	// An empty target also matches between UTF-16 surrogates in Java.
	splitPairs := false
	if target == "" {
		for _, ch := range text {
			if ch > 0xffff {
				count++
				base += 2
				splitPairs = true
			}
		}
	}
	if base > limit || count > 0 && len(replacement) > (limit-base)/count {
		return nil, errors.New("replacement exceeds output limit")
	}
	if !splitPairs {
		return strings.ReplaceAll(text, target, replacement), nil
	}
	var out strings.Builder
	out.Grow(base + count*len(replacement))
	out.WriteString(replacement)
	for _, ch := range text {
		if ch > 0xffff {
			out.WriteRune(utf8.RuneError)
			out.WriteString(replacement)
			ch = utf8.RuneError
		}
		out.WriteRune(ch)
		out.WriteString(replacement)
	}
	return out.String(), nil
}

func (r *templateRenderer) cutText(call *templateHelperCall, scope []loopItem, value any, _ int) (any, error) {
	if !jsonTruthy(value) {
		return "", nil
	}
	text, err := jsonTemplateText(value)
	if err != nil {
		return nil, err
	}
	strip := " "
	if len(call.args) == 2 {
		strip, err = r.textArgument(call.args[1], scope)
		if err != nil {
			return nil, err
		}
	}
	return strings.ReplaceAll(text, strip, ""), nil
}

func utf16Width(text string) int {
	n := 0
	for _, ch := range text {
		n++
		if ch > 0xffff {
			n++
		}
	}
	return n
}

// Leave a valid UTF-8 response if a Java width splits a surrogate pair.
func utf16Prefix(text string, width int) string {
	for i, ch := range text {
		if width == 0 {
			return text[:i]
		}
		width--
		if ch > 0xffff {
			if width == 0 {
				return text[:i] + "�"
			}
			width--
		}
	}
	return text
}
func (r *templateRenderer) abbreviate(call *templateHelperCall, scope []loopItem, value any, _ int) (any, error) {
	width, err := r.stringIndex(call.args[1], scope)
	if err != nil {
		return nil, err
	}
	if width < 4 {
		return nil, errors.New("abbreviate width must be at least 4")
	}
	text, err := jsonTemplateText(value)
	if err != nil {
		return nil, err
	}
	if utf16Width(text) <= width {
		return text, nil
	}
	return utf16Prefix(text, width-3) + "...", nil
}

func tilePadding(pad string, padWidth, units, limit int) (string, error) {
	repeats := units / padWidth
	if repeats > limit/len(pad) {
		return "", errors.New("padding exceeds output limit")
	}
	tail := utf16Prefix(pad, units%padWidth)
	if len(tail) > limit-repeats*len(pad) {
		return "", errors.New("padding exceeds output limit")
	}
	return strings.Repeat(pad, repeats) + tail, nil
}
func (r *templateRenderer) alignText(call *templateHelperCall, scope []loopItem, value any, limit int) (any, error) {
	text, err := jsonTemplateText(value)
	if err != nil {
		return nil, err
	}
	size, err := r.stringIndex(call.options["size"], scope)
	if err != nil {
		return nil, err
	}
	if len(text) > limit {
		return nil, errors.New("aligned text exceeds output limit")
	}
	width := utf16Width(text)
	if size <= width {
		return text, nil
	}
	pad := " "
	if part, ok := call.options["pad"]; ok {
		pad, err = r.textArgument(part, scope)
		if err != nil {
			return nil, err
		}
		if pad == "" {
			pad = " "
		}
	}
	space := size - width
	leftWidth := space / 2
	switch call.name {
	case "rjust":
		leftWidth = space
	case "ljust":
		leftWidth = 0
	}
	padWidth := utf16Width(pad)
	left, err := tilePadding(pad, padWidth, leftWidth, limit-len(text))
	if err != nil {
		return nil, err
	}
	right, err := tilePadding(pad, padWidth, space-leftWidth, limit-len(text)-len(left))
	if err != nil {
		return nil, err
	}
	return left + text + right, nil
}

func (r *templateRenderer) slugify(_ *templateHelperCall, _ []loopItem, value any, limit int) (any, error) {
	text, err := jsonTemplateText(value)
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	for _, ch := range strings.TrimFunc(text, javaWhitespace) {
		switch {
		case javaWhitespace(ch):
			ch = '-'
		case unicode.IsLetter(ch):
			ch = unicode.ToLower(ch)
		case unicode.IsDigit(ch) || ch == '_':
		default:
			continue
		}
		if utf8.RuneLen(ch) > limit-out.Len() {
			return nil, errors.New("slug exceeds output limit")
		}
		out.WriteRune(ch)
	}
	return out.String(), nil
}

func (r *templateRenderer) stripTags(_ *templateHelperCall, _ []loopItem, value any, limit int) (any, error) {
	text, err := jsonTemplateText(value)
	if err != nil {
		return nil, err
	}
	out := joinOutput{limit: limit}
	for {
		start := strings.IndexByte(text, '<')
		if start < 0 {
			break
		}
		end := strings.IndexByte(text[start+1:], '>')
		if end < 0 {
			break
		}
		out.appendText(text[:start])
		if out.err != nil {
			return nil, out.err
		}
		text = text[start+end+2:]
	}
	out.appendText(text)
	return out.String(), out.err
}

func (r *templateRenderer) wordWrap(call *templateHelperCall, scope []loopItem, value any, limit int) (any, error) {
	text, err := jsonTemplateText(value)
	if err != nil {
		return nil, err
	}
	width, err := r.stringIndex(call.args[1], scope)
	if err != nil {
		return nil, err
	}
	if width < 1 {
		width = 1
	}
	out := joinOutput{limit: limit}
	for text != "" {
		text = strings.TrimLeft(text, " ")
		units, lastSpace, boundary := 0, -1, -1
		for i, ch := range text {
			if units > width {
				boundary = i
				break
			}
			if ch == ' ' {
				lastSpace = i
			}
			units++
			if ch > 0xffff {
				units++
			}
		}
		if units <= width {
			out.appendText(text)
			break
		}
		if lastSpace < 0 {
			if boundary < 0 {
				out.appendText(text)
				break
			}
			next := strings.IndexByte(text[boundary:], ' ')
			if next < 0 {
				out.appendText(text)
				break
			}
			lastSpace = boundary + next
		}
		out.appendText(text[:lastSpace])
		out.appendText("\n")
		if out.err != nil {
			return nil, out.err
		}
		text = text[lastSpace+1:]
	}
	return out.String(), out.err
}
