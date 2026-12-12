package rest

import (
	"errors"
	"fmt"
	"regexp"
)

var templateVariableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

type boundVariable struct {
	value any
	size  int
	form  bool
}

func (p *templateParser) declareVariable(call *templateHelperCall, arg templatePart) error {
	name, ok := arg.constant.(string)
	if !ok || !templateVariableName.MatchString(name) {
		return fmt.Errorf("%s requires a literal variable name", call.name)
	}
	if p.variables == nil {
		p.variables = make(map[string]bool)
	}
	p.variables[name] = true
	call.assign = name
	return nil
}

func (r *templateRenderer) bindVariable(name string, value any, form bool) error {
	if r.variables == nil {
		r.variables = make(map[string]boundVariable)
	}
	used := r.variableBytes - r.variables[name].size
	available := maxTemplateOutput - used
	remaining := available
	if !sampleFits(value, &remaining) {
		return errors.New("template variables exceed size limit")
	}
	size := available - remaining
	r.variables[name] = boundVariable{value: value, size: size, form: form}
	r.variableBytes = used + size
	return nil
}

func (r *templateRenderer) variableValue(p templatePart) any {
	v := r.variables[p.key]
	if v.form {
		return formValue(v.value.(*templateJSONObject), p)
	}
	return jsonPropertyValue(v.value, p.properties)
}

func (r *templateRenderer) templateVal(call *templateHelperCall, scope []loopItem) (any, error) {
	part := call.args[0]
	value, err := r.operandValue(part, scope)
	if err != nil {
		return nil, err
	}
	if value == nil {
		fallback, ok := call.options["or"]
		if !ok {
			fallback, ok = call.options["default"]
		}
		if ok {
			part = fallback
			value, err = r.operandValue(part, scope)
			if err != nil {
				return nil, err
			}
		}
	}
	// A single HTTP parameter is exposed as a scalar, repeated parameters as a list.
	if part.collection {
		if values, ok := value.([]any); ok && len(values) == 1 {
			value = values[0]
		}
	}
	if call.assign != "" {
		return nil, r.bindVariable(call.assign, value, false)
	}
	return value, nil
}
