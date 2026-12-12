package rest

import (
	"errors"
	"strings"
)

func (r *templateRenderer) split(call *templateHelperCall, scope []loopItem) ([]any, error) {
	input, err := r.stringArgument(call.args[0], scope)
	if err != nil {
		return nil, err
	}
	delim, err := r.stringArgument(call.args[1], scope)
	if err != nil {
		return nil, err
	}
	// Bound allocations even when a large input consists entirely of delimiters.
	remaining := 65536 - r.steps
	if remaining <= 0 {
		return nil, errors.New("too many template split elements")
	}
	parts := strings.SplitN(input, delim, remaining+1)
	if len(parts) > remaining {
		return nil, errors.New("too many template split elements")
	}
	r.steps += len(parts)
	items := make([]any, len(parts))
	for i, part := range parts {
		items[i] = part
	}
	return items, nil
}
