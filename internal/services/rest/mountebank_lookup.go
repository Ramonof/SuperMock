package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/mountebank"
)

type mbLookup struct {
	Key struct {
		From  json.RawMessage           `json:"from"`
		Using mountebank.SelectorConfig `json:"using"`
		Index int                       `json:"index,omitempty"`
	} `json:"key"`
	FromDataSource struct {
		CSV struct {
			Path      string `json:"path"`
			KeyColumn string `json:"keyColumn"`
			Delimiter string `json:"delimiter,omitempty"`
		} `json:"csv"`
	} `json:"fromDataSource"`
	Into string `json:"into"`
}

func (l mbLookup) rule() (mountebank.Copy, error) {
	csv := l.FromDataSource.CSV
	// A path in an untrusted import never grants filesystem access.
	name := strings.TrimPrefix(csv.Path, "./")
	if !models.ValidCSVSourceName(name) {
		return mountebank.Copy{}, errors.New("lookup path must name a CSV source in this project")
	}
	if csv.Delimiter != "" && csv.Delimiter != "," {
		return mountebank.Copy{}, errors.New("lookup requires a comma-separated project CSV")
	}
	return mountebank.Copy{From: l.Key.From, Using: l.Key.Using, Into: l.Into, Lookup: &mountebank.CSVLookup{Source: name, KeyColumn: csv.KeyColumn, Index: l.Key.Index}}, nil
}

// Snapshot each source at most once per rendered response, even when
// multiple rules look up different keys. Never retain rows across requests.
func (s *Rest) mbLookupRows(ctx context.Context, project int) mountebank.LookupRow {
	tables := map[string]models.CSVTable{}
	remaining := 8 << 20
	return func(source, column, key string) (map[string]string, error) {
		table, ok := tables[source]
		if !ok {
			if local, playback := s.stubProvider.(*playbackStore); playback {
				if read := local.sources[source]; read != nil {
					if snapshot, found := read(); found {
						table = snapshot
					}
				}
			} else {
				data, err := s.readBoundCSV(ctx, project, project, source)
				if err == nil {
					remaining -= len(data.Contents)
					if remaining < 0 {
						return nil, errors.New("Mountebank lookup sources exceed 8 MiB")
					}
					table, err = models.ParseCSVTable(data.Contents)
				}
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return nil, err
				}
			}
			table = table.WithSourceHeaders()
			tables[source] = table
		}
		index := slices.Index(table.Columns, column)
		if index < 0 {
			return nil, nil
		}
		for _, values := range table.Rows {
			if values[index] == key {
				row := make(map[string]string, len(table.Columns))
				for i, name := range table.Columns {
					row[name] = values[i]
				}
				return row, nil
			}
		}
		return nil, nil
	}
}

// An explicit mapping refers to a CSV already stored in SuperMock format.
// Match the original path literally. Never open or send the mapped path.
func (imp *mbImposter) mapLookupSources(sources map[string]string) error {
	if len(sources) == 0 {
		return nil
	}
	used := make(map[string]bool)
	remap := func(b *mbBehavior) {
		if b == nil || b.Lookup == nil {
			return
		}
		csv := &b.Lookup.FromDataSource.CSV
		if name, ok := sources[csv.Path]; ok {
			used[csv.Path] = true
			csv.Path = name
			csv.Delimiter = ""
		}
	}
	for _, stub := range imp.Stubs {
		for _, response := range stub.Responses {
			remap(response.LegacyBehaviors)
			for i := range response.Behaviors {
				remap(&response.Behaviors[i])
			}
		}
	}
	if len(used) != len(sources) {
		return errors.New("--lookup-source path not used in selected Mountebank imposter")
	}
	return nil
}
