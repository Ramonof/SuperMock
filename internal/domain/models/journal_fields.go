package models

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/http/httpguts"
)

type JournalSettings struct {
	RecordResponses        bool     `json:"recordResponses,omitempty"`
	RecordClientIP         bool     `json:"recordClientIp,omitempty"`
	RecordExpressionOutput bool     `json:"recordExpressionOutput,omitempty"`
	RecordWebhookTraffic   bool     `json:"recordWebhookTraffic,omitempty"`
	IncludeBinaryBodies    bool     `json:"includeBinaryBodies,omitempty"`
	RecordOrigin           bool     `json:"recordOrigin,omitempty"`
	RecordURL              bool     `json:"recordUrl,omitempty"`
	RecordBodies           bool     `json:"recordBodies"`
	HeaderNames            []string `json:"headerNames,omitempty"`
	QueryNames             []string `json:"queryNames,omitempty"`
	CookieNames            []string `json:"cookieNames,omitempty"`
}

// Omitted fields retain their stored settings. An empty list disables
// capture for that field type.
type JournalSettingsUpdate struct {
	RecordResponses        *bool    `json:"recordResponses"`
	RecordClientIP         *bool    `json:"recordClientIp"`
	RecordExpressionOutput *bool    `json:"recordExpressionOutput"`
	RecordWebhookTraffic   *bool    `json:"recordWebhookTraffic"`
	IncludeBinaryBodies    *bool    `json:"includeBinaryBodies"`
	RecordOrigin           *bool    `json:"recordOrigin"`
	RecordURL              *bool    `json:"recordUrl"`
	RecordBodies           *bool    `json:"recordBodies"`
	HeaderNames            []string `json:"headerNames"`
	QueryNames             []string `json:"queryNames"`
	CookieNames            []string `json:"cookieNames"`
}

func (u *JournalSettingsUpdate) Validate() error {
	if u.RecordResponses == nil && u.RecordClientIP == nil && u.RecordExpressionOutput == nil && u.RecordWebhookTraffic == nil && u.IncludeBinaryBodies == nil && u.RecordBodies == nil && u.RecordURL == nil && u.RecordOrigin == nil && u.HeaderNames == nil && u.QueryNames == nil && u.CookieNames == nil {
		return errors.New("provide a journal capture setting")
	}
	for i, name := range u.HeaderNames {
		if !httpguts.ValidHeaderFieldName(name) {
			return fmt.Errorf("invalid header name %q", name)
		}
		u.HeaderNames[i] = http.CanonicalHeaderKey(name)
	}
	for _, name := range u.QueryNames {
		if name == "" || !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
			return errors.New("invalid query parameter name")
		}
	}
	for _, name := range u.CookieNames {
		if !httpguts.ValidHeaderFieldName(name) {
			return fmt.Errorf("invalid cookie name %q", name)
		}
	}
	slices.Sort(u.CookieNames)
	u.CookieNames = slices.Compact(u.CookieNames)
	slices.Sort(u.HeaderNames)
	u.HeaderNames = slices.Compact(u.HeaderNames)
	slices.Sort(u.QueryNames)
	u.QueryNames = slices.Compact(u.QueryNames)
	return nil
}

type ExpressionOutput struct {
	StubID    int    `json:"stubId"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

type ExpressionDiagnostics struct {
	Outputs []ExpressionOutput `json:"outputs"`
	Omitted int                `json:"omitted,omitempty"`
}

type JournalFields struct {
	ClientIP              string                 `json:"clientIp,omitempty"`
	StubMetadata          StubMetadata           `json:"stubMetadata,omitempty"`
	ExpressionDiagnostics *ExpressionDiagnostics `json:"expressionDiagnostics,omitempty"`
	Scheme                string                 `json:"scheme,omitempty"`
	Host                  string                 `json:"host,omitempty"`
	Port                  int                    `json:"port,omitempty"`
	URL                   string                 `json:"url,omitempty"`
	Headers               map[string][]string    `json:"headers,omitempty"`
	Query                 map[string][]string    `json:"queryParameters,omitempty"`
	Cookies               map[string][]string    `json:"cookies,omitempty"`
}

func (f *JournalFields) Value() (driver.Value, error) {
	if f == nil {
		return nil, nil
	}
	data, err := json.Marshal(f)
	return string(data), err
}

func (f *JournalFields) Scan(v any) error {
	switch data := v.(type) {
	case []byte:
		return json.Unmarshal(data, f)
	case string:
		return json.Unmarshal([]byte(data), f)
	default:
		return fmt.Errorf("unexpected journal fields type %T", v)
	}
}

// Missing map entries were never captured; an empty slice records an
// observed absence. This distinction matters for absent and NOT filters.
func (f *JournalFields) Matches(rules *RequestConditions) bool {
	if rules.ClientIP != nil && (f.ClientIP == "" || !rules.ClientIP.acceptsValue(f.ClientIP, true, false)) {
		return false
	}
	if rules.BasicAuthCredentials != nil && !rules.BasicAuthCredentials.MatchesRequest(&http.Request{Header: http.Header(f.Headers)}) {
		return false
	}
	if rules.URL != nil {
		path, _, _ := strings.Cut(f.URL, "?")
		if f.URL == "" || !rules.URL.Accepts(path, f.URL) {
			return false
		}
	}
	matches := func(patterns map[string]StringMatcher, data map[string][]string) bool {
		for name, pattern := range patterns {
			values, observed := data[name]
			if !observed || !pattern.accepts(values) {
				return false
			}
		}
		return true
	}
	return matches(rules.Headers, f.Headers) && matches(rules.QueryParameters, f.Query) && matches(rules.Cookies, f.Cookies)
}

func (s JournalSettings) CaptureFields(r *http.Request) *JournalFields {
	collect := func(names []string, lookup func(string) []string) map[string][]string {
		if len(names) == 0 {
			return nil
		}
		result := make(map[string][]string, len(names))
		for _, name := range names {
			values := lookup(name)
			if slices.ContainsFunc(values, func(v string) bool { return !utf8.ValidString(v) || strings.ContainsRune(v, 0) }) {
				continue
			}
			result[name] = append([]string{}, values...)
		}
		return result
	}
	f := &JournalFields{Headers: collect(s.HeaderNames, func(name string) []string {
		if name == "Host" && r.Host != "" {
			return []string{r.Host}
		}
		return r.Header.Values(name)
	})}
	if len(s.QueryNames) > 0 {
		query := r.URL.Query()
		f.Query = collect(s.QueryNames, func(name string) []string { return query[name] })
	}
	if len(s.CookieNames) > 0 {
		values := make(map[string][]string)
		for _, cookie := range r.Cookies() {
			values[cookie.Name] = append(values[cookie.Name], cookie.Value)
		}
		f.Cookies = collect(s.CookieNames, func(name string) []string { return values[name] })
	}
	if s.RecordClientIP {
		f.ClientIP = ClientIP(r)
	}
	if f.ClientIP == "" && len(f.Headers)+len(f.Query)+len(f.Cookies) == 0 {
		return nil
	}
	return f
}
