package rest

import "testing"

func TestPreviousOpenAPIGroupsMatchGeneratedKeys(t *testing.T) {
	groups, err := previousOpenAPIGroups(contractOutcomes)
	if err != nil {
		t.Fatal(err)
	}
	stubs, err := compileOpenAPIStubs([]byte(contractOutcomes), 1, true, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stubs {
		if s.OpenAPIGroupKey == nil || groups[*s.OpenAPISourceKey] != *s.OpenAPIGroupKey {
			t.Fatal(s.Name)
		}
	}
	if len(groups) != len(stubs) {
		t.Fatal(len(groups), len(stubs))
	}
}
