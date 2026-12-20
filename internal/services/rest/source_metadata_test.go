package rest

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type metadataTestStore struct {
	*accessTestStore
	kind  string
	reads int
}

func (s *metadataTestStore) SourcePage(ctx context.Context, user int, admin bool, id int, q string, limit, offset int) ([]models.SourceEntry, int, error) {
	entries, n, err := s.accessTestStore.SourcePage(ctx, user, admin, id, q, limit, offset)
	if len(entries) > 0 {
		entries[0].Kind = s.kind
	}
	return entries, n, err
}

func (s *metadataTestStore) SourceMetadata(ctx context.Context, e models.SourceEntry, preview bool) (models.SourceMetadata, models.CSVSourceData, error) {
	data := models.CSVSourceData{}
	if preview && e.Kind == "csv" {
		data.Contents = "sku,qty\n" + strings.Repeat("box,6\n", 11)
		data.ColumnTypes = models.CSVColumnTypes{"qty": {Type: "INTEGER"}}
	}
	return models.SourceMetadata{SourceEntry: e, Version: 4}, data, nil
}

func (s *metadataTestStore) SelectDatabaseRows(ctx context.Context, recipient, owner int, name string, build dbsource.BuildSelection) (models.CSVTable, error) {
	id, ok := models.SourceScope(ctx)
	if ok && id == 7 && recipient == 3 && owner == 3 && name == "stock" && build("postgresql", "stock").Clause == " LIMIT 10" {
		s.reads++
	}
	return models.ParseCSVTable("sku\nbox\n")
}

func TestDirectoryMetadataRequiresExplicitRowPreview(t *testing.T) {
	store := &metadataTestStore{accessTestStore: &accessTestStore{testStore: &testStore{}, role: "viewer"}, kind: "database"}
	service := New(nil, store, store, store, store)
	get := func(query string, want int) []map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		req := mux.SetURLVars(httptest.NewRequest("GET", "/data-sources/7/metadata"+query, nil), map[string]string{"source_id": "7", "action": "metadata"})
		service.accessAs(w, req, utils.Principal{UserID: 8, Role: "user"})
		if w.Code != want {
			t.Fatal(query, w)
		}
		if want != 200 {
			return nil
		}
		var response struct {
			DataSource struct {
				Version int
				Type    string
				Rows    []map[string]any
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.DataSource.Version != 4 || response.DataSource.Type != strings.ToUpper(store.kind) {
			t.Fatal(w, err)
		}
		return response.DataSource.Rows
	}
	get("?data-view=full", 400)
	get("?data-view=none&data-view=preview", 400)
	get("?data-view=%GG", 400)
	if get("", 200) != nil || get("?data-view=none", 200) != nil || store.reads != 0 {
		t.Fatal("implicit read")
	}
	if rows := get("?data-view=preview", 200); len(rows) != 1 || rows[0]["sku"] != "box" || store.reads != 1 {
		t.Fatal(rows, store.reads)
	}
	store.kind = "csv"
	if rows := get("?data-view=preview", 200); len(rows) != 10 || rows[9]["qty"] != float64(6) {
		t.Fatal(rows)
	}
	store.role = ""
	get("?data-view=preview", 404)
}
