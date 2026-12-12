package rest

import "errors"

func (r *templateRenderer) templateArray(args []templatePart, scope []loopItem) ([]any, error) {
	items := make([]any, 0, len(args))
	remaining := maxTemplateOutput - len(args) - 1
	for _, arg := range args {
		if err := r.loopStep(); err != nil {
			return nil, err
		}
		v, err := r.operandValue(arg, scope)
		if err != nil {
			return nil, err
		}
		if !sampleFits(v, &remaining) {
			return nil, errors.New("generated array exceeds size limit")
		}
		items = append(items, v)
	}
	return items, nil
}
