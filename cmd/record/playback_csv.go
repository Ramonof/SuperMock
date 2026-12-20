package main

import (
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
)

type localSourceSpec struct {
	Name    string        `yaml:"name"`
	CloudID string        `yaml:"cloud_id,omitempty"`
	Type    string        `yaml:"type"`
	File    string        `yaml:"file,omitempty"`
	Path    string        `yaml:"path,omitempty"`
	Columns []localColumn `yaml:"columns,omitempty"`
}
type localColumn struct {
	Name   string `yaml:"name"`
	Type   string `yaml:"type"`
	Format string `yaml:"format,omitempty"`
	Locale string `yaml:"locale,omitempty"`
}
type playbackCatalog struct {
	byID    rest.PlaybackSources
	sources []*localCSV
}
type localCSV struct {
	config, file, name string
	key, alias         string
	header             []string
	types              models.CSVColumnTypes
	active             atomic.Pointer[csvSnapshot]
}

type csvSnapshot struct {
	hash  [sha256.Size]byte
	table models.CSVTable
}

func (s *localCSV) lookup() (models.CSVTable, bool) {
	if snapshot := s.active.Load(); snapshot != nil {
		return snapshot.table, true
	}
	return models.CSVTable{}, false
}

func loadPlaybackSources(config string, specs map[string]localSourceSpec, logger *log.Logger) (*playbackCatalog, error) {
	c := &playbackCatalog{byID: make(rest.PlaybackSources)}
	keys := make([]string, 0, len(specs))
	for key := range specs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	aliases := map[string]string{}
	for _, key := range keys {
		spec := specs[key]
		if !models.ValidCSVSourceName(key) || strings.TrimSpace(spec.Name) == "" {
			return nil, fmt.Errorf("data source %q requires a valid key and a name", key)
		}
		if id := spec.CloudID; id != "" {
			if !models.ValidCSVSourceName(id) || aliases[id] != "" {
				return nil, fmt.Errorf("data source %q has invalid or ambiguous cloud_id", key)
			}
			aliases[id] = key
		}
		switch strings.ToUpper(spec.Type) {
		case "DATABASE":
			logger.Printf("Warning: data source %q is a DATABASE source and cannot be served locally", spec.Name)
			continue
		case "CSV":
		default:
			return nil, fmt.Errorf("unknown data source type for %q", key)
		}
		source, err := prepareLocalCSV(config, key, spec)
		if err != nil {
			return nil, fmt.Errorf("data source %q: %w", key, err)
		}
		source.key = key
		if _, shadowed := specs[spec.CloudID]; !shadowed {
			source.alias = spec.CloudID
		}
		c.sources = append(c.sources, source)
		c.byID[key] = source.lookup
		if _, err := source.load(); err != nil {
			logger.Printf("Warning: data source %q: %v", spec.Name, err)
		} else {
			logger.Printf("Loaded data source %q (%s)", spec.Name, csvCount(len(source.active.Load().table.Rows), "row"))
		}
	}
	for id, key := range aliases {
		// A local key shadows a Cloud ID even if its file is unavailable.
		if _, exists := specs[id]; !exists {
			c.byID[id] = c.byID[key]
		}
	}
	return c, nil
}

func prepareLocalCSV(config, key string, spec localSourceSpec) (*localCSV, error) {
	file := spec.File
	if spec.Path != "" {
		if file != "" {
			return nil, errors.New("choose file or path")
		}
		file = spec.Path
	}
	if file == "" {
		file = filepath.Join("data-sources", key+".csv")
	}
	if !filepath.IsLocal(file) || !strings.EqualFold(filepath.Ext(file), ".csv") || strings.Contains(file, ":") {
		return nil, errors.New("expected a project-relative .csv file")
	}
	if len(spec.Columns) == 0 || len(spec.Columns) > 128 {
		return nil, errors.New("expected 1 to 128 columns")
	}
	s := &localCSV{config: config, file: filepath.Clean(file), name: spec.Name, types: models.CSVColumnTypes{}}
	for _, col := range spec.Columns {
		name := strings.ToLower(strings.TrimSpace(col.Name))
		if name == "" || strings.ContainsAny(col.Name, "\r\n\x00") {
			return nil, errors.New("invalid column name")
		}
		s.header = append(s.header, col.Name)
		s.types[name] = models.CSVColumnType{Type: strings.ToUpper(col.Type), Format: col.Format, Locale: col.Locale}
	}
	// Validate the declaration even if the source file is missing.
	var header strings.Builder
	writer := csv.NewWriter(&header)
	_ = writer.Write(s.header)
	writer.Flush()
	if _, err := (models.CSVSourceData{Contents: header.String(), ColumnTypes: s.types}).Table(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *localCSV) load() (bool, error) {
	dir := filepath.Dir(s.config)
	if sub := filepath.Dir(s.file); sub != "." {
		checked, err := pullDirectory(s.config, "", sub)
		if err != nil {
			return false, err
		}
		dir = checked
	}
	raw, err := readExchangeFile(filepath.Join(dir, filepath.Base(s.file)), models.MaxCSVBytes)
	if err != nil {
		return false, fmt.Errorf("cannot read %q as a CSV file within 2 MiB", s.file)
	}
	hash := sha256.Sum256(raw)
	if old := s.active.Load(); old != nil && old.hash == hash {
		return false, nil
	}
	table, err := s.parse(string(raw))
	if err != nil {
		return false, err
	}
	s.active.Store(&csvSnapshot{hash, table})
	return true, nil
}

func (s *localCSV) parse(raw string) (models.CSVTable, error) {
	var empty models.CSVTable
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(raw, "\uFEFF")))
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil || len(header) != len(s.header) {
		return empty, errors.New("CSV header does not match columns")
	}
	for i, name := range header {
		if name != s.header[i] {
			return empty, errors.New("CSV header does not match columns")
		}
	}
	var normalized strings.Builder
	w := csv.NewWriter(&normalized)
	_ = w.Write(header)
	for line := 2; ; line++ {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(row) > len(header) || line > 10001 {
			return empty, fmt.Errorf("invalid or excessive CSV row %d", line)
		}
		for len(row) < len(header) {
			row = append(row, "")
		}
		for i, value := range row {
			if value == "" && s.types[strings.ToLower(strings.TrimSpace(header[i]))].Type != "STRING" {
				return empty, fmt.Errorf("empty typed value at row %d column %q", line, header[i])
			}
		}
		if len(row) == 1 && row[0] == "" {
			w.Flush()
			normalized.WriteString("\"\"\n")
		} else {
			_ = w.Write(row)
		}
		if normalized.Len() > models.MaxCSVBytes {
			return empty, errors.New("normalized CSV exceeds 2 MiB")
		}
	}
	w.Flush()
	table, err := (models.CSVSourceData{Contents: normalized.String(), ColumnTypes: s.types}).Table()
	return table.WithSourceHeaders(), err
}

// The watch loop is the only writer. Each alias points to the same snapshot.
func (c *playbackCatalog) refresh(logger *log.Logger, warnings map[*localCSV]string, services ...*playbackService) {
	for _, source := range c.sources {
		changed, err := source.load()
		if err != nil {
			if warnings[source] != err.Error() {
				logger.Printf("Warning: data source %q: %v", source.name, err)
				warnings[source] = err.Error()
			}
			continue
		}
		delete(warnings, source)
		if changed {
			updated := 0
			for _, service := range services {
				snapshot := service.current.Load()
				if snapshot != nil && (snapshot.referencedSources[source.key] || source.alias != "" && snapshot.referencedSources[source.alias]) {
					updated++
				}
			}
			logger.Printf("Reloaded data source %q (%s), updated %s", source.name, csvCount(len(source.active.Load().table.Rows), "row"), csvCount(updated, "service"))
		}
	}
}

func csvCount(n int, unit string) string {
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", n, unit)
}
