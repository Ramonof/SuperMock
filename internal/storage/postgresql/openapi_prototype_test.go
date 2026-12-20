package postgresql

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestPrototypeWritesAndRollsBackTogether(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := context.Background()
	on, off := true, false
	set := func(doc string, enable *bool, revision *int64) error {
		return s.PutOpenAPIContract(ctx, 1, models.OpenAPIContract{Mode: "soft", Document: doc}, revision, models.OpenAPIStubGeneration{GenerateDocument: enable})
	}
	read := func() models.OpenAPIContract {
		t.Helper()
		c, err := s.OpenAPIContract(ctx, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if err := set("initial", &on, nil); err != nil {
		t.Fatal(err)
	}
	initial := read()
	if !initial.GenerateDocument || initial.GenerateStubs {
		t.Fatal(initial)
	}
	stub := models.RestStub{Name: "manual", ProjectId: 1, Path: "/test", Method: "GET", Type: "text", ResponseBody: "first", QueryParams: "{}", ResponseSequence: "[]"}
	merge := func(c models.OpenAPIContract, saved models.RestStub) (string, error) {
		if saved.ID <= 0 || c.Document == "" {
			t.Fatal(c, saved)
		}
		return "projected " + saved.ResponseBody, nil
	}
	saved, err := s.WriteRestStubWithContract(ctx, stub, false, merge)
	if err != nil {
		t.Fatal(err)
	}
	next := read()
	if next.Document != "projected first" || next.Revision <= initial.Revision {
		t.Fatal(next)
	}
	if err := set("stale", nil, &initial.Revision); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	rejected := errors.New("rejected")
	fail := func(models.OpenAPIContract, models.RestStub) (string, error) { return "", rejected }
	saved.ResponseBody = "second"
	if _, err := s.WriteRestStubWithContract(ctx, saved, true, fail); !errors.Is(err, rejected) {
		t.Fatal(err)
	}
	row, err := s.Stub(ctx, "1", strconv.Itoa(saved.ID))
	if err != nil || row.ResponseBody != "first" || read() != next {
		t.Fatal(row, err)
	}
	if err := set("new", nil, &next.Revision); err != nil || !read().GenerateDocument {
		t.Fatal(err)
	}
	if _, err := s.WriteRestStubWithContract(ctx, saved, true, merge); err != nil || read().Document != "projected second" {
		t.Fatal(err)
	}
	if err := set("disabled", &off, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteRestStubWithContract(ctx, saved, true, fail); err != nil || read().Document != "disabled" {
		t.Fatal(err)
	}
}
