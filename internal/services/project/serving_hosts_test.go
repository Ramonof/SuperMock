package project

import (
	"github.com/gorilla/mux"
	"testing"
)

func TestServingHostConfiguration(t *testing.T) {
	for _, raw := range []string{"eu=https://eu.mock.test", "default=https://else.test", "x=http://127.0.0.1", "a=https://else.test,b=https://else.test", "eu=https://api.test", "eu=https://else.test/path", "eu=https://user:pwd@else.test", "a=https://one.test,b=https://nested.one.test"} {
		t.Setenv("SUPERMOCK_MOCK_HOSTS", raw)
		if _, err := MockRouter(mux.NewRouter(), mux.NewRouter(), &mockHostFixture{}, nil, "mock.test", "https://api.test"); err == nil {
			t.Error(raw)
		}
	}
}
