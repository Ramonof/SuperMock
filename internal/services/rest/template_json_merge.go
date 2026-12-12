package rest

import "errors"

func (r *templateRenderer) mergeJSON(call *templateHelperCall, scope []loopItem, limit int) (string, error) {
	base, err := r.pathDocument(templatePart{pathSource: &call.args[0]}, scope)
	if err != nil {
		return "", err
	}
	left, ok := base.value.(*templateJSONObject)
	if !ok {
		return "", errors.New("jsonMerge requires a base object")
	}
	var patch *templateJSONDocument
	if len(call.args) == 2 {
		patch, err = r.pathDocument(templatePart{pathSource: &call.args[1]}, scope)
	} else {
		var input string
		input, err = r.renderJSONBlock(call.body, scope)
		if err == nil {
			err = r.checkJSONInput(input)
		}
		patch = new(templateJSONDocument)
		if err == nil {
			err = patch.parse(input)
		}
	}
	if err != nil {
		return "", err
	}
	right, ok := patch.value.(*templateJSONObject)
	if !ok {
		return "", errors.New("jsonMerge requires an object to merge")
	}
	removeNulls, err := r.booleanOption(call, "removeNulls", scope, false)
	if err != nil {
		return "", err
	}
	result, err := r.mergeJSONObjects(left, right, removeNulls)
	if err != nil {
		return "", err
	}
	return writeTemplateJSON(result, false, limit)
}

func (r *templateRenderer) mergeJSONObjects(left, right *templateJSONObject, removeNulls bool) (*templateJSONObject, error) {
	if len(left.keys)+len(right.keys) > 65536-r.steps {
		return nil, errors.New("jsonMerge exceeds template processing limit")
	}
	r.steps += len(left.keys) + len(right.keys)
	result := &templateJSONObject{fields: make(map[string]any, len(left.keys))}
	for _, key := range left.keys {
		value := left.fields[key]
		if replacement, found := right.fields[key]; found {
			if removeNulls && replacement == nil {
				continue
			}
			oldObject, oldOK := value.(*templateJSONObject)
			newObject, newOK := replacement.(*templateJSONObject)
			if oldOK && newOK {
				merged, err := r.mergeJSONObjects(oldObject, newObject, removeNulls)
				if err != nil {
					return nil, err
				}
				value = merged
			} else {
				value = replacement
			}
		}
		result.SetValueForKey(key, value)
	}
	for _, key := range right.keys {
		if _, found := left.fields[key]; !found && !(removeNulls && right.fields[key] == nil) {
			result.SetValueForKey(key, right.fields[key])
		}
	}
	return result, nil
}
