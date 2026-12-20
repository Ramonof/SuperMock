package models

type StateOperation struct {
	Operation string  `json:"operation"`
	Context   string  `json:"context,omitempty"`
	Key       string  `json:"key,omitempty"`
	Value     *string `json:"value,omitempty"`
}

func (s RestStub) StateOperations() []StateOperation {
	if s.RequestConditions == nil {
		return nil
	}
	return s.RequestConditions.StateOperations
}

// DynamicState is scoped to a project and the lifetime of one transaction.
type DynamicState interface {
	List(contextName string, limit int) ([]string, error)
	Get(contextName, key string) (*string, error)
	Set(contextName, key, value string) error
	Delete(contextName, key string) error
	DeleteContext(contextName string) error
}

type StateMatcher struct {
	Context string       `json:"context,omitempty"`
	Key     string       `json:"key"`
	Matcher *BodyMatcher `json:"matcher"`
}

type StateAddress struct{ Context, Key string }

func (m StateMatcher) Matches(value string, present bool) bool {
	return m.Matcher != nil && m.Matcher.matches(&bodyMatchInput{body: []byte(value), statePresent: &present})
}

func (s RestStub) StateMatchers() []StateMatcher {
	if s.RequestConditions == nil {
		return nil
	}
	return s.RequestConditions.StateMatchers
}
