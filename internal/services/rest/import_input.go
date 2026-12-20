package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/recording"
	"github.com/google/uuid"
)

type importInput struct {
	file   []byte
	wait   time.Duration
	rules  *RecordingRules
	policy recording.Policy
}

var importTimeout = regexp.MustCompile(`^PT([0-9]+H)?([0-9]+M)?([0-9]+(\.[0-9]{1,9})?S)?$`)

func (in *importInput) config(data []byte) error {
	var cfg map[string]map[string]json.RawMessage
	if !utf8.Valid(data) || !json.Valid(data) || !uniquePattern(json.NewDecoder(bytes.NewReader(data)), 0) || json.Unmarshal(data, &cfg) != nil || len(cfg) != 1 || cfg["import"] == nil {
		return errors.New("expected a JSON import configuration with unique fields")
	}
	opts := cfg["import"]
	for key := range opts {
		switch key {
		case "syncTimeout", "stubTemplateTransformationRules", "duplicatePolicy":
		default:
			return fmt.Errorf("unknown import option %q", key)
		}
	}
	if raw := opts["duplicatePolicy"]; raw != nil {
		if json.Unmarshal(raw, &in.policy) != nil || !in.policy.Valid() {
			return errors.New("expected duplicatePolicy ignore, overwrite, create_new or create_scenarios")
		}
	}
	if raw := opts["stubTemplateTransformationRules"]; raw != nil {
		rules, err := CompileRecordingRules(raw)
		if err != nil {
			return err
		}
		in.rules = rules
	}
	if raw := opts["syncTimeout"]; raw != nil {
		var value string
		if json.Unmarshal(raw, &value) != nil || !importTimeout.MatchString(value) || len(value) <= 2 {
			return errors.New("expected a non-negative ISO 8601 syncTimeout such as PT3S")
		}
		wait, err := time.ParseDuration(strings.ToLower(value[2:]))
		if err != nil {
			return errors.New("invalid syncTimeout")
		}
		in.wait = wait
	}
	return nil
}

func readImportInput(w http.ResponseWriter, r *http.Request) (importInput, error) {
	in := importInput{wait: 3 * time.Second}
	r.Body = http.MaxBytesReader(w, r.Body, wireProjectLimit)
	media := ""
	if h := r.Header.Get("Content-Type"); h != "" {
		var err error
		media, _, err = mime.ParseMediaType(h)
		if err != nil {
			return in, errors.New("invalid import content type")
		}
	}
	if media != "multipart/form-data" {
		var err error
		in.file, err = io.ReadAll(r.Body)
		return in, err
	}
	parts, err := r.MultipartReader()
	if err != nil {
		return in, errors.New("invalid multipart import")
	}
	var config []byte
	for {
		part, err := parts.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return in, err
		}
		switch part.FormName() {
		case "file":
			if in.file != nil {
				return in, errors.New("duplicate import file")
			}
			in.file, err = io.ReadAll(part)
		case "config":
			if config != nil {
				return in, errors.New("duplicate import config")
			}
			config, err = io.ReadAll(io.LimitReader(part, (1<<20)+1))
			if len(config) > 1<<20 {
				return in, errors.New("import config exceeds 1 MiB")
			}
		default:
			return in, errors.New("expected only file and config parts")
		}
		if err != nil {
			return in, err
		}
	}
	if len(in.file) == 0 {
		return in, errors.New("missing or empty import file")
	}
	if config != nil {
		err = in.config(config)
		return in, err
	}
	return in, nil
}

func (in importInput) rows(project int) ([]models.RestStub, error) {
	if json.Valid(in.file) {
		dec := json.NewDecoder(bytes.NewReader(in.file))
		dec.UseNumber()
		if !utf8.Valid(in.file) || !uniquePattern(dec, 0) {
			return nil, errors.New("expected UTF-8 JSON with unique fields")
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(in.file, &fields); err != nil {
			return nil, errors.New("expected an import object")
		}
		if fields["imposters"] != nil || fields["protocol"] != nil && fields["stubs"] != nil {
			if in.rules != nil || in.policy != "" {
				return nil, errors.New("request transformations and duplicate policies require WireMock-compatible mappings")
			}
			if len(in.file) > mbImportLimit {
				return nil, errors.New("Mountebank import exceeds 5 MiB")
			}
			for _, k := range []string{"request", "mappings", "log", "item", "openapi", "swagger"} {
				if fields[k] != nil {
					return nil, errors.New("ambiguous import format")
				}
			}
			imp, err := parseMB(in.file, 0)
			if err != nil {
				return nil, err
			}
			rows, err := imp.convert(project)
			if err != nil {
				return nil, err
			}
			for i := range rows {
				rows[i].MappingUUID = uuid.NewString()
			}
			return rows, nil
		}
	}
	items, err := ReadImportFile(in.file)
	if err != nil {
		return nil, err
	}
	if len(items) > wireFileLimit {
		return nil, errors.New("too many mappings")
	}
	if err := items.Transform(in.rules); err != nil {
		return nil, err
	}
	remaining := wireProjectLimit
	rows := make([]models.RestStub, 0, len(items))
	for i, item := range items {
		if in.rules != nil {
			raw, err := json.Marshal(item)
			if err != nil || len(raw) > remaining {
				return nil, errors.New("transformed mappings exceed 20 MiB")
			}
			remaining -= len(raw)
		}
		row, err := item.stub(project)
		if err != nil {
			return nil, fmt.Errorf("mapping %d: %w", i+1, err)
		}
		id, ok := mappingUUID(item)
		if !ok {
			return nil, fmt.Errorf("mapping %d: invalid UUID", i+1)
		}
		row.MappingUUID = id
		rows = append(rows, row)
	}
	return rows, nil
}
