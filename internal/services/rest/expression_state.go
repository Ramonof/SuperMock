package rest

import (
	"context"
	"errors"

	"SuperStub/internal/domain/models"
)

// One cache per request, shared across candidates. Reads stay lazy, including
// missing keys, and the normal response renderer still sees post-action state.
type expressionState struct {
	ctx         context.Context
	project     int
	store       dynamicStateStorage
	readDefault func() (string, error)
	values      map[models.StateAddress]*string
	lists       map[string][]string
	bytes       int
	err         error
}

func (s *expressionState) bind(r *templateRenderer, guards *stateGuards, stub models.RestStub) {
	r.setDefaultContext(func() (string, error) {
		source, err := s.readDefault()
		if err != nil {
			s.err = err
		}
		return source, err
	})
	r.stateLookup = s.lookup
	r.stateList = s.list
	if len(stub.StateOperations()) == 0 {
		return
	}
	r.stateLookup = func(name, key string) (*string, error) {
		v, err := s.lookup(name, key)
		if err == nil {
			g := guards.forStub(stub.ID)
			if g.lookups == nil {
				g.lookups = map[models.StateAddress]*string{}
			}
			g.lookups[models.StateAddress{Context: name, Key: key}] = v
		}
		return v, err
	}
	r.stateList = func(name string, limit int) ([]string, error) {
		v, err := s.list(name, limit)
		if err == nil {
			g := guards.forStub(stub.ID)
			if g.lists == nil {
				g.lists = map[string][]string{}
			}
			g.lists[name] = v
		}
		return v, err
	}
}

func (s *expressionState) available() error {
	if s.err == nil && (len(s.values)+len(s.lists) >= 100 || s.bytes >= maxTemplateOutput) {
		s.err = errors.New("state lookup budget exceeded")
	}
	return s.err
}

func (s *expressionState) lookup(name, key string) (*string, error) {
	addr := models.StateAddress{Context: name, Key: key}
	if v, ok := s.values[addr]; ok {
		return v, nil
	}
	if err := s.available(); err != nil {
		return nil, err
	}
	v, err := s.store.ReadDynamicState(s.ctx, s.project, name, key)
	if err != nil {
		s.err = err
		return nil, err
	}
	if v != nil {
		if len(*v) > maxTemplateOutput-s.bytes {
			s.err = errors.New("state value exceeds expression limit")
			return nil, s.err
		}
		s.bytes += len(*v)
	}
	if s.values == nil {
		s.values = make(map[models.StateAddress]*string)
	}
	s.values[addr] = v
	return v, nil
}

func (s *expressionState) list(name string, _ int) ([]string, error) {
	if values, ok := s.lists[name]; ok {
		return values, nil
	}
	if err := s.available(); err != nil {
		return nil, err
	}
	values, err := s.store.ListDynamicState(s.ctx, s.project, name, maxTemplateOutput-s.bytes)
	if err != nil {
		s.err = err
		return nil, err
	}
	for _, v := range values {
		s.bytes += len(v) + 1
	}
	if s.bytes > maxTemplateOutput {
		s.err = errors.New("state collection exceeds expression limit")
		return nil, s.err
	}
	if s.lists == nil {
		s.lists = make(map[string][]string)
	}
	s.lists[name] = values
	return values, nil
}
