package models

// Lower priorities are served first. Older API clients omit the field.
func (s RestStub) EffectivePriority() int32 {
	if s.Priority == nil {
		return 5
	}
	return *s.Priority
}
