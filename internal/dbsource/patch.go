package dbsource

import "errors"

var ErrInvalidPatch = errors.New("invalid database connection changes")

// A patch distinguishes omitted fields from explicit zero values. Apply it
// under the same row lock as the write so concurrent edits cannot get lost.
type Patch struct {
	Name, Driver, Host, Database, Username, SSLMode, Password *string
	Port                                                      *int
}

func (p Patch) Apply(old Config) (Input, error) {
	input := Input{Config: old}
	if p == (Patch{}) {
		return input, ErrInvalidPatch
	}
	for _, field := range []struct{ value, destination *string }{
		{p.Name, &input.Name}, {p.Driver, &input.Driver}, {p.Host, &input.Host},
		{p.Database, &input.Database}, {p.Username, &input.Username},
		{p.SSLMode, &input.SSLMode}, {p.Password, &input.Password},
	} {
		if field.value != nil {
			if *field.value == "" {
				return Input{}, ErrInvalidPatch
			}
			*field.destination = *field.value
		}
	}
	if p.Port != nil {
		input.Port = *p.Port
	}
	if err := input.Config.Validate(); err != nil {
		return Input{}, ErrInvalidPatch
	}
	if input.Password == "" && !input.Config.SameDestination(old) {
		return Input{}, ErrPasswordRequired
	}
	return input, nil
}
