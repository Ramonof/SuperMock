package rest

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/mockjwt"
	"SuperStub/internal/mocksign"
)

type templateRenderer struct {
	signer               func() (*mocksign.Signer, error)
	signatures           int
	mockKeys             func() (*mockjwt.Keys, error)
	signedTokens         int
	multipartParts       *templateJSONObject
	scopedState          *string
	defaultStateContext  func() (string, error)
	stateList            func(string, int) ([]string, error)
	stateLookup          func(string, string) (*string, error)
	requestVariables     map[string]boundVariable
	requestVariableBytes int
	previousValue        *string
	plainText            bool
	instant              time.Time
	jsonOutput           *jsonStringState
	request              requestMetadata
	rows                 models.CSVTable
	rowDocument          templateJSONDocument
	contract             *errorTemplate
	readBody             func() ([]byte, error)
	body, encoded        string
	bodyRead             bool
	document             templateJSONDocument
	xmlDoc               models.XMLTemplateDocument
	iterations, steps    int
	randomBytes          int
	variables            map[string]boundVariable
	variableBytes        int
	formBytes            int
	loopItems            map[*templateLoop][]loopItem
	pathConditions       map[*templatePart]bool
}

type loopItem struct {
	jsonValue    any
	requestList  bool
	key          *string
	node         models.XMLTemplateNode
	detail       *string
	index, count int
}

func (r *templateRenderer) render(source string, limit int) (string, error) {
	parts, err := compileTemplate(source, r.contract != nil, r.requestVariables)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	r.variables = maps.Clone(r.requestVariables)
	r.variableBytes = r.requestVariableBytes
	r.formBytes = 0
	r.loopItems = nil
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
		if r.jsonOutput != nil {
			r.jsonOutput.literal(p.literal)
		}
		if p.field == "stateContext" {
			if err := r.writeStateContext(out, p.helper, scope, limit); err != nil {
				return err
			}
			continue
		}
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
		if p.helper != nil && p.helper.assign != "" {
			v, err := r.helperValue(p.helper, scope, maxTemplateOutput)
			if err != nil {
				return err
			}
			if v == nil {
				continue
			}
			// An assignment helper can emit a default value when no binding was made.
			p.field, p.constant, p.helper = "constant", v, nil
		}
		var value string
		var err error
		if r.jsonOutput != nil {
			value, err = r.jsonSubstitution(p, scope, limit-out.Len())
		} else {
			value, err = r.value(p, scope, limit-out.Len())
		}
		if err != nil {
			return err
		}
		if len(value) > limit-out.Len() {
			return errors.New("rendered template exceeds size limit")
		}
		if !r.plainText && r.jsonOutput == nil && !p.raw && (r.contract == nil || !r.contract.json) {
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
	if p.loop.context != nil {
		selected, err := r.operandValue(*p.loop.context, scope)
		if err != nil {
			return err
		}
		if _, number := selected.(json.Number); !number && !jsonTruthy(selected) {
			return r.write(out, p.loop.fallback, scope, limit)
		}
		return r.write(out, p.loop.body, append(scope, loopItem{jsonValue: selected}), limit)
	}
	items, err := r.iterable(p, scope)
	if err != nil {
		return err
	}
	var prefix, separator, suffix string
	if p.field == "arrayJoin" {
		_, delim := p.helper.joinArguments()
		separator, err = r.stringArgument(delim, scope)
		if err != nil {
			return err
		}
		prefix, err = r.joinAffix(p.helper, "prefix", scope)
		if err != nil {
			return err
		}
		suffix, err = r.joinAffix(p.helper, "suffix", scope)
		if err != nil {
			return err
		}
	}
	writeLiteral := func(value string) error {
		if value == "" {
			return nil
		}
		return r.write(out, []templatePart{{literal: value}}, scope, limit)
	}
	if err := writeLiteral(prefix); err != nil {
		return err
	}
	if len(items) == 0 {
		if err := r.write(out, p.loop.fallback, scope, limit); err != nil {
			return err
		}
	}
	r.iterations += len(items)
	if r.iterations > 4096 {
		return errors.New("too many template loop iterations")
	}
	for i, item := range items {
		if i > 0 {
			if err := writeLiteral(separator); err != nil {
				return err
			}
		}
		item.index, item.count = i, len(items)
		if err := r.write(out, p.loop.body, append(scope, item), limit); err != nil {
			return err
		}
	}
	return writeLiteral(suffix)
}

func (r *templateRenderer) collectionItems(key string, remaining int) ([]loopItem, error) {
	m := r.request
	if key == "path" {
		if m.path == "/" || m.path == "" {
			return nil, nil
		}
		if len(m.segments) > remaining {
			return nil, errors.New("too many template loop iterations")
		}
		items := make([]loopItem, len(m.segments))
		for i, v := range m.segments {
			items[i].jsonValue = v
		}
		return items, nil
	}
	obj, err := r.requestMap(key, remaining)
	if err != nil {
		return nil, err
	}
	return jsonLoopItems(obj, remaining)
}

// Keep the ListOrSingle JSON shape without changing request metadata.
func (r *templateRenderer) requestMap(key string, remaining int) (*templateJSONObject, error) {
	var groups map[string][]string
	switch key {
	case "query":
		groups = r.request.query
	case "headers":
		if r.request.request != nil {
			groups = r.request.request.Header
		}
	case "cookies":
		groups = r.request.cookies
	}
	if len(groups) > remaining {
		return nil, errors.New("too many template request keys")
	}
	obj := &templateJSONObject{fields: make(map[string]any, len(groups)), mimeHeaders: key == "headers", requestValues: true}
	total := 0
	for _, k := range slices.Sorted(maps.Keys(groups)) {
		values := groups[k]
		total += len(values)
		r.steps += 1 + len(values)
		if total > 4096 || r.steps > 65536 {
			return nil, errors.New("too many template request values")
		}
		switch len(values) {
		case 0:
			continue
		case 1:
			obj.SetValueForKey(k, values[0])
		default:
			list := make([]any, len(values))
			for j, v := range values {
				list[j] = v
			}
			obj.SetValueForKey(k, list)
		}
	}
	return obj, nil
}

func (r *templateRenderer) iterable(p templatePart, scope []loopItem) ([]loopItem, error) {
	remaining := 4096 - r.iterations
	if p.hasPathArguments() {
		value, err := r.operandValue(p, scope)
		if err != nil {
			return nil, err
		}
		return jsonLoopItems(value, remaining)
	}
	switch p.field {
	case "csvRows":
		if len(r.rows.Rows) > remaining {
			return nil, errors.New("too many template loop iterations")
		}
		rows, err := r.dataItems()
		if err != nil {
			return nil, err
		}
		return jsonLoopItems(rows, remaining)
	case "arrayJoin":
		args, _ := p.helper.joinArguments()
		values := make([]any, 0, len(args))
		budget := maxTemplateOutput
		for i, arg := range args {
			v, err := r.operandValue(arg, scope)
			if err != nil {
				return nil, err
			}
			if i == 0 {
				if list, ok := v.([]any); ok {
					return jsonLoopItems(list, remaining)
				}
			}
			if !sampleFits(v, &budget) {
				return nil, errors.New("arrayJoin values exceed size limit")
			}
			values = append(values, v)
		}
		return jsonLoopItems(values, remaining)
	case "listState", "pickRandom", "split", "array", "arrayAdd", "arrayRemove", "range", "formData", "val", "parseJson", "jsonSort":
		v, err := r.helperValue(p.helper, scope, maxTemplateOutput)
		if err != nil {
			return nil, err
		}
		return jsonLoopItems(v, remaining)
	case "query", "headers", "cookies":
		values := r.request.values(p)
		if len(values) > remaining {
			return nil, errors.New("too many template loop iterations")
		}
		items := make([]loopItem, len(values))
		for i, value := range values {
			items[i].jsonValue = value
		}
		return items, nil
	case "errors":
		if len(r.contract.details) > remaining {
			return nil, errors.New("too many template loop iterations")
		}
		items := make([]loopItem, len(r.contract.details))
		for i := range items {
			items[i].detail = &r.contract.details[i]
		}
		return items, nil
	case "parts":
		v, err := r.partReference(p)
		if err != nil {
			return nil, err
		}
		return jsonLoopItems(v, remaining)
	case "variable":
		v := r.variableValue(p)
		if s, ok := v.(string); ok && (r.variables[p.key].form || isRequestMap(r.variables[p.key].value)) && len(p.properties) == 1 {
			v = []any{s}
		}
		return jsonLoopItems(v, remaining)
	case "jsonItem":
		return jsonLoopItems(scopedJSONValue(p, scope), remaining)
	}
	if items, ok := r.loopItems[p.loop]; ok {
		return items, nil
	}
	var items []loopItem
	if p.field == "requestCollection" {
		var err error
		items, err = r.collectionItems(p.key, remaining)
		if err != nil {
			return nil, err
		}
	} else if p.field == "jsonPath" {
		doc, err := r.pathDocument(p, scope)
		if err != nil {
			return nil, err
		}
		items, err = doc.items(p.path, remaining)
		if err != nil {
			return nil, err
		}
	} else {
		if err := r.loadBody(); err != nil {
			return nil, err
		}
		nodes, err := r.xmlDoc.Nodes(r.body, p.xmlPath, p.field == "soapXPath", remaining)
		if err != nil {
			return nil, err
		}
		items = make([]loopItem, len(nodes))
		for i, n := range nodes {
			items[i].node = n
		}
	}
	// Whole request collections and absolute body selections are invariant across outer iterations.
	if len(scope) > 0 && p.pathSource == nil {
		if r.loopItems == nil {
			r.loopItems = make(map[*templateLoop][]loopItem)
		}
		r.loopItems[p.loop] = items
	}
	return items, nil
}

func (r *templateRenderer) value(p templatePart, scope []loopItem, limit int) (string, error) {
	if p.calendar != nil {
		v, err := r.calendarValue(p.calendar, scope)
		if err != nil {
			return "", err
		}
		return jsonTemplateText(v)
	}
	if p.helper != nil {
		v, err := r.helperValue(p.helper, scope, limit)
		if err != nil {
			return "", err
		}
		if p.helper.name == "listState" {
			values := v.([]any)
			var text strings.Builder
			text.WriteByte('[')
			for i, entry := range values {
				if i > 0 {
					text.WriteString(", ")
				}
				text.WriteString(entry.(string))
				if text.Len() >= limit {
					return "", errors.New("state collection exceeds template limit")
				}
			}
			text.WriteByte(']')
			return text.String(), nil
		}
		if !sampleFits(v, &limit) {
			return "", errors.New("rendered template exceeds size limit")
		}
		return jsonTemplateText(v)
	}
	if p.operands != nil {
		matched, err := r.evaluatePredicate(p, scope)
		return strconv.FormatBool(matched), err
	}
	switch p.field {
	case "constant":
		return jsonTemplateText(p.constant)
	case "parts", "multipart":
		v, err := r.operandValue(p, scope)
		if err != nil {
			return "", err
		}
		return jsonTemplateText(v)
	case "previousValue":
		if r.previousValue == nil {
			return "", nil
		}
		return *r.previousValue, nil
	case "variable":
		v := r.variableValue(p)
		if values, ok := v.([]any); ok && (r.variables[p.key].form || len(p.properties) == 1 && isRequestMap(r.variables[p.key].value)) && len(values) > 0 {
			v = values[0]
		}
		return jsonTemplateText(v)
	case "jsonItem":
		value := scopedJSONValue(p, scope)
		item := scope[len(scope)-1-p.depth]
		if values, ok := value.([]any); ok && (item.requestList && len(p.properties) == 0 || isRequestMap(item.jsonValue) && len(p.properties) == 1) {
			value, _ = indexedValue(values, 0)
		}
		return jsonTemplateText(value)
	case "@key", "loopKey":
		item := scope[len(scope)-1-p.depth]
		if item.key != nil {
			return *item.key, nil
		}
		if p.field == "loopKey" {
			return strconv.Itoa(item.index), nil
		}
		return "", nil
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
	case "jsonPath":
		if p.hasPathArguments() {
			value, err := r.operandValue(p, scope)
			if err != nil {
				return "", err
			}
			if !sampleFits(value, &limit) {
				return "", errors.New("rendered JSONPath exceeds size limit")
			}
			return jsonTemplateText(value)
		}
		doc, err := r.pathDocument(p, scope)
		if err != nil {
			return "", err
		}
		return doc.selectValue(p.path, limit)
	case "body", "bodyAsBase64", "xPath", "soapXPath":
		if err := r.loadBody(); err != nil {
			return "", err
		}
		switch p.field {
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
