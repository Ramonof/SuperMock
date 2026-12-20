package rest

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type extractBodyCriteria struct {
	Text   *bodyThreshold `json:"textSizeThreshold,omitempty"`
	Binary *bodyThreshold `json:"binarySizeThreshold,omitempty"`
}

type bodyThreshold int64

var bodySizePattern = regexp.MustCompile(`(?i)^([0-9]+(?:\.[0-9]+)?)\s*(b|kb|mb|gb)?$`)

func (n *bodyThreshold) UnmarshalJSON(raw []byte) error {
	value := string(raw)
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
	}
	invalid := errors.New("invalid recording body size")
	if len(value) > 64 {
		return invalid
	}
	parts := bodySizePattern.FindStringSubmatch(strings.TrimSpace(value))
	if parts == nil {
		return invalid
	}
	quantity, ok := new(big.Rat).SetString(parts[1])
	if !ok {
		return invalid
	}
	power := map[string]int{"kb": 10, "mb": 20, "gb": 30}[strings.ToLower(parts[2])]
	scaled := new(big.Int).Lsh(quantity.Num(), uint(power))
	scaled.Quo(scaled, quantity.Denom())
	if !scaled.IsInt64() {
		return invalid
	}
	*n = bodyThreshold(scaled.Int64())
	return nil
}

var recordingTextMIME = regexp.MustCompile(`(?i)text|json|xml|html|yaml|csv|x-www-form-urlencoded`)

func recordingBytes(s models.RestStub) ([]byte, error) {
	if s.Type == "base64" {
		return base64.StdEncoding.DecodeString(s.ResponseBody)
	}
	return []byte(s.ResponseBody), nil
}

// Evaluate each result independently. Snapshots must never modify the staged response.
func (c *extractBodyCriteria) apply(s *models.RestStub) error {
	if c == nil || s.ResponseBody == "" || (s.Type != "text" && s.Type != "base64") {
		return nil
	}
	var headers responseHeaders
	if err := json.Unmarshal([]byte(s.ResponseHeaders), &headers); err != nil {
		return err
	}
	media, _, _ := strings.Cut(headers.first("Content-Type"), ";")
	threshold := c.Text
	var size bodyThreshold
	if s.Type == "base64" || (media != "" && !recordingTextMIME.MatchString(media)) || binaryResponse(http.Header(headers), []byte(s.ResponseBody)) {
		threshold = c.Binary
		if threshold == nil {
			return nil
		}
		data, err := recordingBytes(*s)
		if err != nil {
			return err
		}
		size = bodyThreshold(len(data))
	} else {
		if threshold == nil {
			return nil
		}
		// WireMock compares Java String.length(), i.e. UTF-16 code units.
		for _, r := range s.ResponseBody {
			size++
			if r > 0xffff {
				size++
			}
		}
	}
	if size > *threshold {
		if s.RequestConditions == nil {
			s.RequestConditions = &models.RequestConditions{}
		}
		s.RequestConditions.RecordedBodyFile = true
	}
	return nil
}

func recordedFileName(s models.RestStub) string {
	if s.RequestConditions == nil || !s.RequestConditions.RecordedBodyFile || s.MappingUUID == "" {
		return ""
	}
	switch s.Type {
	case "text":
		return "recorded-" + s.MappingUUID + ".txt"
	case "base64":
		return "recorded-" + s.MappingUUID + ".bin"
	}
	return ""
}

func recordingFileKey(name string) string {
	stem, ext, _ := strings.Cut(name, ".")
	key, ok := strings.CutPrefix(stem, "recorded-")
	if !ok || (ext != "txt" && ext != "bin") || len(key) != 36 {
		return ""
	}
	id, err := uuid.Parse(key)
	if err != nil || id.String() != key {
		return ""
	}
	return key
}

// Persistent files share the mapping's storage, authorization and lifetime.
// Preview mappings have no backing row, so return their bytes in the bundle.
func referenceRecordedFile(s models.RestStub, res *wireResponse) error {
	name := recordedFileName(s)
	if name == "" || len(res.Transformers) > 0 {
		return nil
	}
	res.Body, res.Base64, res.FileName = nil, nil, &name
	if s.MappingTemporary {
		return embedRecordingFile(s, res)
	}
	return nil
}

func embedRecordingFile(s models.RestStub, res *wireResponse) error {
	data, err := recordingBytes(s)
	if err != nil {
		return err
	}
	res.Parameters = &wireTransformerParameters{Files: map[string][]byte{*res.FileName: data}}
	return nil
}

func (res *wireResponse) storeRecordedFile(s *models.RestStub) error {
	name := *res.FileName
	data := res.Parameters.Files[name]
	if data == nil || len(res.Parameters.Files) != 1 || res.Parameters.Disable != nil || len(res.Transformers) != 0 || res.Body != nil || res.Base64 != nil || res.JSON != nil || res.Fault != "" {
		return errors.New("expected one static recorded response file")
	}
	if strings.HasSuffix(name, ".bin") || binaryResponse(nil, data) {
		s.Type, s.ResponseBody = "base64", base64.StdEncoding.EncodeToString(data)
	} else {
		s.ResponseBody = string(data)
	}
	if s.RequestConditions == nil {
		s.RequestConditions = &models.RequestConditions{}
	}
	s.RequestConditions.RecordedBodyFile = true
	return nil
}

func (s *Rest) readRecordingFile(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	name := mux.Vars(r)["filename"]
	key := recordingFileKey(name)
	if key == "" || r.URL.RawQuery != "" {
		http.NotFound(w, r)
		return
	}
	store, ok := s.stubProvider.(mappingReader)
	if !ok {
		http.Error(w, "mapping storage unavailable", 500)
		return
	}
	stub, err := store.MappingByKey(r.Context(), project, key)
	if err != nil {
		mappingReadError(w, r, err)
		return
	}
	if name != recordedFileName(stub) {
		http.NotFound(w, r)
		return
	}
	body, err := recordingBytes(stub)
	if err != nil {
		http.Error(w, "cannot read recorded response", 500)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}
