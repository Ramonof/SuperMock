package rest

import (
	"errors"

	"SuperStub/internal/domain/models"
)

func (r *templateRenderer) formatXML(call *templateHelperCall, scope []loopItem, limit int) (string, error) {
	pretty, err := r.prettyFormat(call, scope)
	if err != nil {
		return "", err
	}
	input, err := r.helperText(call, scope)
	if err != nil {
		return "", err
	}
	work := 1 + len(input)/1024
	if len(input) > maxTemplateOutput || work > 65536-r.steps {
		return "", errors.New("template XML input exceeds processing limit")
	}
	r.steps += work
	return models.FormatTemplateXML(input, pretty, limit)
}
