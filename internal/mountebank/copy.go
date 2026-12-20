package mountebank

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// Copy is stored as data in the imported response. Request values are never
// parsed as templates or interpreted as regular expression replacements.
type Copy struct {
	From   json.RawMessage `json:"from"`
	Into   string          `json:"into"`
	Using  SelectorConfig  `json:"using"`
	Lookup *CSVLookup      `json:"lookup,omitempty"`
}

type SelectorConfig struct {
	Method   string            `json:"method"`
	Selector string            `json:"selector"`
	NS       map[string]string `json:"ns,omitempty"`
	Options  *struct {
		IgnoreCase bool `json:"ignoreCase,omitempty"`
		Multiline  bool `json:"multiline,omitempty"`
	} `json:"options,omitempty"`
}

type CSVLookup struct {
	Source    string `json:"source"`
	KeyColumn string `json:"keyColumn"`
	Index     int    `json:"index,omitempty"`
}

// LookupRow obtains one project-scoped row. A missing key leaves tokens intact.
type LookupRow func(source, column, key string) (map[string]string, error)

type copyRule struct {
	field, name, token string
	lookup             *CSVLookup
	selectValues       func(*input, string, string) []string
}
type CopyPlan struct{ rules []copyRule }

func CompileCopies(copies []Copy) (CopyPlan, error) {
	var plan CopyPlan
	if len(copies) == 0 || len(copies) > 32 {
		return plan, errors.New("expected 1 to 32 copy behaviors")
	}
	for _, c := range copies {
		rule, err := c.compile()
		if err != nil {
			return CopyPlan{}, err
		}
		plan.rules = append(plan.rules, rule)
	}
	return plan, nil
}

func (c Copy) compile() (copyRule, error) {
	rule := copyRule{token: c.Into, lookup: c.Lookup}
	if l := rule.lookup; l != nil && (l.Index < 0 || l.Index >= 65536 || l.Source == "" || strings.TrimSpace(l.KeyColumn) == "" || len(l.KeyColumn) > 512) {
		return rule, errors.New("invalid CSV lookup source, key column or index")
	}
	if rule.token == "" || len(rule.token) > 1024 || c.Using.Selector == "" || len(c.Using.Selector) > 4096 {
		return rule, errors.New("invalid copy token or selector")
	}
	if json.Unmarshal(c.From, &rule.field) == nil {
		switch rule.field {
		case "body", "method", "path", "ip", "requestFrom":
		default:
			return rule, errors.New("unsupported copy source")
		}
	} else {
		var from map[string]string
		if json.Unmarshal(c.From, &from) != nil || len(from) != 1 {
			return rule, errors.New("expected one copy source")
		}
		for field, name := range from {
			rule.field, rule.name = field, name
		}
		if rule.name == "" {
			return rule, errors.New("missing copy field name")
		}
		switch rule.field {
		case "headers":
			if !httpguts.ValidHeaderFieldName(rule.name) {
				return rule, errors.New("invalid copy header name")
			}
		case "query", "form":
		default:
			return rule, errors.New("unsupported named copy source")
		}
	}
	if c.Using.Method != "xpath" && c.Using.NS != nil {
		return rule, errors.New("copy namespaces require xpath")
	}
	switch c.Using.Method {
	case "jsonpath", "xpath":
		if c.Using.Options != nil {
			return rule, errors.New("copy options require regex")
		}
		config := map[string]any{"selector": c.Using.Selector}
		if c.Using.NS != nil {
			config["ns"] = c.Using.NS
		}
		cfg, _ := json.Marshal(config)
		var selectValues selector
		var err error
		if c.Using.Method == "xpath" {
			selectValues, err = xpathSelector(cfg, true)
		} else {
			selectValues, err = (options{sensitive: true}).jsonSelector(cfg)
		}
		if err != nil {
			return rule, err
		}
		rule.selectValues = copySelector(selectValues)
	case "regex":
		opts := c.Using.Options
		pattern, err := predicatePattern(c.Using.Selector, opts == nil || !opts.IgnoreCase)
		if err != nil {
			return rule, err
		}
		if opts != nil && opts.Multiline {
			pattern = "(?m)" + pattern
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return rule, err
		}
		rule.selectValues = func(_ *input, _, raw string) []string {
			return re.FindStringSubmatch(raw)
		}
	default:
		return rule, errors.New("unsupported copy selector method")
	}
	return rule, nil
}

// Structured selectors return indexed values. Match the string conversion
// used by Mountebank's token replacement, including false, zero and null.
func copySelector(s selector) func(*input, string, string) []string {
	return func(in *input, field, raw string) []string {
		values, ok := s(in, field, raw)
		if !ok {
			return nil
		}
		if len(values) > 65536 {
			in.err = errCopySize
			return nil
		}
		result := make([]string, len(values))
		budget := 4 << 20
		for i, value := range values {
			result[i] = copyValue(value, 0)
			budget -= len(result[i])
			if budget < 0 {
				in.err = errCopySize
				return nil
			}
		}
		return result
	}
}

func copyValue(value any, depth int) string {
	switch v := value.(type) {
	case string:
		return v
	case map[string]any:
		return "[object Object]"
	case []any:
		if depth >= 64 {
			return ""
		}
		var b strings.Builder
		for i, item := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			if item != nil {
				b.WriteString(copyValue(item, depth+1))
			}
		}
		return b.String()
	default:
		data, _ := json.Marshal(v)
		return string(data)
	}
}

type replacement struct {
	token   string
	values  []string
	columns map[string]string
}
type Replacements struct{ items []replacement }

// URL values are normally grouped in a map. Preserve the original order
// when keys differ only in case, including percent-encoded field names.
func firstCopyParam(raw, name string) []string {
	for pair := range strings.SplitSeq(raw, "&") {
		key, value, _ := strings.Cut(pair, "=")
		decoded, err := url.QueryUnescape(key)
		if err != nil || !strings.EqualFold(decoded, name) {
			continue
		}
		v, err := url.QueryUnescape(value)
		if err == nil {
			return []string{v}
		}
	}
	return nil
}

func (p CopyPlan) Select(req *http.Request, path string, readBody func() ([]byte, error), lookup LookupRow) (Replacements, error) {
	in := input{request: req, path: path, readBody: readBody}
	var result Replacements
	for _, rule := range p.rules {
		var candidates []string
		switch rule.field {
		case "query":
			candidates = firstCopyParam(req.URL.RawQuery, rule.name)
		case "form":
			in.loadBody(true)
			if in.form != nil {
				candidates = firstCopyParam(in.body, rule.name)
			}
		default:
			candidates = in.values(rule.field, rule.name, true)
		}
		if in.err != nil {
			return Replacements{}, in.err
		}
		if len(candidates) == 0 {
			continue
		}
		values := rule.selectValues(&in, rule.field, candidates[0])
		if in.err != nil {
			return Replacements{}, in.err
		}
		if l := rule.lookup; l != nil {
			if l.Index >= len(values) {
				continue
			}
			if lookup == nil {
				return Replacements{}, errors.New("missing CSV lookup provider")
			}
			row, err := lookup(l.Source, l.KeyColumn, values[l.Index])
			if err != nil {
				return Replacements{}, err
			}
			if len(row) > 0 {
				result.items = append(result.items, replacement{token: rule.token, columns: row})
			}
		} else if len(values) > 0 {
			result.items = append(result.items, replacement{token: rule.token, values: values})
		}
	}
	return result, nil
}

var errCopySize = errors.New("Mountebank copy output exceeds size limit")

func (r Replacements) Apply(value string, remaining *int) (string, error) {
	for _, sub := range r.items {
		if !strings.Contains(value, sub.token) {
			continue
		}
		var out strings.Builder
		for {
			prefix, tail, ok := strings.Cut(value, sub.token)
			if len(prefix) > *remaining-out.Len() {
				return "", errCopySize
			}
			out.WriteString(prefix)
			if !ok {
				break
			}
			replacement := sub.token
			if sub.columns != nil {
				if value, n, found := columnValue(sub.columns, tail); found {
					replacement, tail = value, tail[n:]
				}
			} else {
				replacement = sub.values[0]
			}
			if sub.columns == nil && len(tail) > 2 && tail[0] == '[' {
				i := 1
				for i < len(tail) && tail[i] >= '0' && tail[i] <= '9' {
					i++
				}
				if i > 1 && i < len(tail) && tail[i] == ']' {
					n, err := strconv.Atoi(tail[1:i])
					if err == nil && n < len(sub.values) && strconv.Itoa(n) == tail[1:i] {
						replacement = sub.values[n]
						tail = tail[i+1:]
					}
				}
			}
			if len(replacement) > *remaining-out.Len() {
				return "", errCopySize
			}
			out.WriteString(replacement)
			value = tail
		}
		value = out.String()
	}
	if len(value) > *remaining {
		return "", errCopySize
	}
	*remaining -= len(value)
	return value, nil
}

// Check only a bounded column suffix. In particular a long run of
// unmatched opening brackets must not rescan the response for every token.
func columnValue(row map[string]string, tail string) (string, int, bool) {
	if len(tail) < 3 || tail[0] != '[' {
		return "", 0, false
	}
	end := "]"
	start := 1
	if tail[1] == '\'' || tail[1] == '"' {
		end = tail[1:2] + "]"
		start++
	}
	limit := min(len(tail), start+512+len(end))
	i := strings.Index(tail[start:limit], end)
	if i < 0 {
		return "", 0, false
	}
	value, ok := row[tail[start:start+i]]
	return value, start + i + len(end), ok
}
