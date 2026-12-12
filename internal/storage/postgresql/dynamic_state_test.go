package postgresql

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

func TestDynamicStateTransactions(t *testing.T) {
	a := auditTestStorage(t, 54)
	b := &Storage{db: journalTestDB(t)}
	var schema string
	if err := a.db.Get(&schema, "SELECT current_schema()"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.db.Exec("SET search_path TO " + pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec("INSERT INTO projects(name) VALUES ('other')"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	results := make(chan error, 16)
	for i := 0; i < 16; i++ {
		s := []*Storage{a, b}[i%2]
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- s.WithDynamicState(ctx, 1, func(tx models.DynamicState) error {
				v, err := tx.Get("cart", "item")
				if err != nil {
					return err
				}
				next := "x"
				if v != nil {
					next += *v
				}
				return tx.Set("cart", "item", next)
			})
		}()
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	assertValue := func(proj int, contextName, key string, want *string) {
		t.Helper()
		got, err := a.ReadDynamicState(ctx, proj, contextName, key)
		if err != nil || (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Fatal(got, want, err)
		}
	}
	all := strings.Repeat("x", 16)
	assertValue(1, "cart", "item", &all)
	assertValue(2, "cart", "item", nil)
	assertValue(1, "other", "item", nil)
	abort := errors.New("abort")
	err := b.WithDynamicState(ctx, 1, func(tx models.DynamicState) error {
		if err := tx.DeleteContext("cart"); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	assertValue(1, "cart", "item", &all)
	if err := b.WithDynamicState(ctx, 1, func(tx models.DynamicState) error {
		if err := tx.Set("", "item", ""); err != nil {
			return err
		}
		if err := tx.Set("cart", "other", "keep"); err != nil {
			return err
		}
		return tx.Delete("cart", "item")
	}); err != nil {
		t.Fatal(err)
	}
	empty, keep := "", "keep"
	assertValue(1, "", "item", &empty)
	assertValue(1, "cart", "other", &keep)
	assertValue(1, "cart", "item", nil)
	if _, err := a.db.Exec("DELETE FROM projects WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	assertValue(1, "", "item", nil)
}
