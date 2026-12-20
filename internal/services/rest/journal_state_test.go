package rest

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type journalStateStore struct {
	*testStore
	value string
	calls int
}

func (s *journalStateStore) JournalStateSnapshot(_ context.Context, project int, keys []string) (string, map[models.StateAddress]string, error) {
	s.calls++
	if project != 7 || len(keys) != 1 || keys[0] != "flag" {
		return "", nil, errors.New("unexpected snapshot")
	}
	return "team-{{request.headers.X-Team}}", map[models.StateAddress]string{
		{Context: "team-a", Key: "flag"}: s.value, {Context: "team-", Key: "flag"}: "yes",
	}, nil
}

func TestJournalStateCapturedContext(t *testing.T) {
	store := &journalStateStore{testStore: &testStore{}, value: "yes"}
	service := New(nil, store, store, store, store)
	compile := func(expr string) models.JournalMatcher {
		t.Helper()
		raw := `{"customMatcher":{"name":"require-state","parameters":{"requirements":[{"context":"` + expr + `","key":"flag","equalTo":"yes"}]}}}`
		req := mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(raw)), map[string]string{"project_id": "7"})
		opts, err := service.requestJournalOptions(httptest.NewRecorder(), req, true)
		if err != nil {
			t.Fatal(err)
		}
		return opts.filter.Custom
	}
	check := func(m models.JournalMatcher, entry models.RestRequestLog, want bool) {
		t.Helper()
		if ok, err := m.MatchRecord(context.Background(), entry); err != nil || ok != want {
			t.Fatal(ok, want, err)
		}
	}
	match := compile("")
	store.value = "no"
	entry := models.RestRequestLog{Path: "/x", RequestFields: &models.JournalFields{Headers: map[string][]string{"X-Team": {"a"}}}}
	check(match, entry, true)
	entry.RequestFields = nil
	check(match, entry, false)
	entry.RequestFields = &models.JournalFields{Headers: map[string][]string{"X-Team": {}}}
	check(match, entry, true)
	if store.calls != 1 {
		t.Fatal(store.calls)
	}
	entry.RequestFields.Headers["X-Team"] = []string{"a"}
	check(compile(""), entry, false)
	store.value = "yes"
	for _, expr := range []string{"team-{{request.query.team}}", "team-{{request.cookies.team}}", "team-{{request.host}}", "team-{{request.body}}", "team-{{request.id}}"} {
		check(compile(expr), entry, false)
	}
	body := "a"
	entry.RequestBody = &body
	check(compile("team-{{request.body}}"), entry, true)
	binary := []byte("a")
	entry.RequestBody = nil
	entry.BinaryBody = &binary
	check(compile("team-{{request.body}}"), entry, true)
}
