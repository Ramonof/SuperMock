package rest

import (
	"errors"
	"slices"

	"SuperStub/internal/domain/models"
)

// Matching runs before delays and before taking the project's write lock.
// Retain the resolved addresses, not the templates (which may use random
// values), and only check the candidate that will actually commit writes.
type stateGuards map[int]*stateGuard
type stateGuard struct {
	addresses []models.StateAddress
	lookups   map[models.StateAddress]*string
	lists     map[string][]string
}

var errStaleState = errors.New("state changed before the request could be applied")

func (g *stateGuards) forStub(id int) *stateGuard {
	if *g == nil {
		*g = make(stateGuards)
	}
	if (*g)[id] == nil {
		(*g)[id] = &stateGuard{}
	}
	return (*g)[id]
}

func (g *stateGuard) check(tx models.DynamicState, rules []models.StateMatcher) error {
	if g == nil {
		return nil
	}
	for i, a := range g.addresses {
		value, err := tx.Get(a.Context, a.Key)
		if err != nil {
			return err
		}
		var text string
		if value != nil {
			text = *value
		}
		if !rules[i].Matches(text, value != nil) {
			return errStaleState
		}
	}
	for a, old := range g.lookups {
		value, err := tx.Get(a.Context, a.Key)
		if err != nil {
			return err
		}
		if (value == nil) != (old == nil) || value != nil && *value != *old {
			return errStaleState
		}
	}
	for name, old := range g.lists {
		values, err := tx.List(name, maxTemplateOutput)
		if err != nil {
			return err
		}
		if !slices.Equal(values, old) {
			return errStaleState
		}
	}
	return nil
}
