package mountebank

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// Predicates keeps a single matching tree per stub. Splitting an OR into
// separate stubs would give each branch its own response sequence.
type Predicates struct {
	raw   json.RawMessage
	match check
}
type check func(*input) bool
type input struct {
	request               *http.Request
	path                  string
	query, form           url.Values
	readBody              func() ([]byte, error)
	body                  string
	jsonParsed, jsonValid bool
	jsonBody              any
	loaded                bool
	err                   error
}

func Compile(nodes []json.RawMessage) (*Predicates, error) {
	raw, err := json.Marshal(nodes)
	if err != nil {
		return nil, err
	}
	var p Predicates
	if err = p.UnmarshalJSON(raw); err != nil {
		return nil, err
	}
	return &p, nil
}
func (p *Predicates) MarshalJSON() ([]byte, error) { return bytes.Clone(p.raw), nil }
func (p *Predicates) UnmarshalJSON(raw []byte) error {
	var nodes []json.RawMessage
	if len(raw) > 5<<20 || json.Unmarshal(raw, &nodes) != nil || len(nodes) == 0 {
		return errors.New("expected nonempty Mountebank predicates up to 5 MiB")
	}
	c := compiler{remaining: 256}
	match, err := c.group(nodes, false, 0)
	if err != nil {
		return err
	}
	*p = Predicates{raw: bytes.Clone(raw), match: match}
	return nil
}

func (p *Predicates) Matches(r *http.Request, path string, readBody func() ([]byte, error)) (bool, error) {
	in := input{request: r, path: path, query: r.URL.Query(), readBody: readBody}
	ok := p.match(&in)
	return ok && in.err == nil, in.err
}

func (in *input) values(field, name string, sensitive bool) []string {
	var params url.Values
	switch field {
	case "ip", "requestFrom":
		// Mountebank reads the socket, never the proxy headers. Its socketName
		// concatenates the port directly, even when the address is IPv6.
		host, port, err := net.SplitHostPort(in.request.RemoteAddr)
		if err != nil {
			return []string{in.request.RemoteAddr}
		}
		if field == "requestFrom" && port != "" && port != "0" {
			host += ":" + port
		}
		return []string{host}
	case "path":
		return []string{in.path}
	case "method":
		return []string{in.request.Method}
	case "headers":
		if strings.EqualFold(name, "Host") {
			return []string{in.request.Host}
		}
		return in.request.Header.Values(name)
	case "query":
		params = in.query
	case "body", "form":
		in.loadBody(field == "form")
		if in.err != nil {
			return nil
		}
		if field == "body" {
			return []string{in.body}
		}
		params = in.form
	}
	if sensitive {
		return params[name]
	}
	var found []string
	for k, v := range params {
		if strings.EqualFold(k, name) {
			found = append(found, v...)
		}
	}
	return found
}

func (in *input) loadBody(form bool) {
	if !in.loaded {
		data, err := in.readBody()
		in.loaded, in.err, in.body = true, err, string(data)
	}
	if form && in.err == nil && in.form == nil {
		media, _, _ := mime.ParseMediaType(in.request.Header.Get("Content-Type"))
		if media == "application/x-www-form-urlencoded" {
			in.form, in.err = url.ParseQuery(in.body)
		}
	}
}

type compiler struct{ remaining int }

type options struct {
	sensitive    bool
	except       *regexp.Regexp
	selectValues selector
}

func (o options) strip(value string) string {
	if o.except == nil {
		return value
	}
	return o.except.ReplaceAllString(value, "")
}

func (c *compiler) group(nodes []json.RawMessage, anyOf bool, depth int) (check, error) {
	if len(nodes) == 0 {
		return nil, errors.New("expected nonempty logical predicate array")
	}
	var checks []check
	for _, raw := range nodes {
		fn, err := c.node(raw, depth)
		if err != nil {
			return nil, err
		}
		checks = append(checks, fn)
	}
	return combine(checks, anyOf), nil
}
func combine(checks []check, anyOf bool) check {
	return func(in *input) bool {
		for _, fn := range checks {
			ok := fn(in)
			if in.err != nil {
				return false
			}
			if ok == anyOf {
				return anyOf
			}
		}
		return !anyOf
	}
}
func (c *compiler) node(raw json.RawMessage, depth int) (check, error) {
	c.remaining--
	if depth > 16 || c.remaining < 0 {
		return nil, errors.New("Mountebank predicates too complex")
	}
	var p map[string]json.RawMessage
	if json.Unmarshal(raw, &p) != nil {
		return nil, errors.New("expected predicate object")
	}
	flag, hasFlag := p["caseSensitive"]
	if hasFlag && string(flag) != "false" && string(flag) != "true" {
		return nil, errors.New("caseSensitive must be boolean")
	}
	opts := options{sensitive: string(flag) == "true"}
	delete(p, "caseSensitive")
	if comment, ok := p["comment"]; ok {
		var text *string
		if json.Unmarshal(comment, &text) != nil || text == nil {
			return nil, errors.New("expected a predicate comment string")
		}
		delete(p, "comment")
	}
	except, hasExcept := p["except"]
	if hasExcept {
		var pattern *string
		if json.Unmarshal(except, &pattern) != nil || pattern == nil {
			return nil, errors.New("except requires a regular expression string")
		}
		if *pattern != "" {
			expr, err := predicatePattern(*pattern, opts.sensitive)
			if err != nil {
				return nil, err
			}
			opts.except, err = regexp.Compile(expr)
			if err != nil {
				return nil, err
			}
		}
		delete(p, "except")
	}
	if config, ok := p["jsonpath"]; ok {
		var err error
		opts.selectValues, err = opts.jsonSelector(config)
		if err != nil {
			return nil, err
		}
		delete(p, "jsonpath")
	}
	if config, ok := p["xpath"]; ok {
		if opts.selectValues != nil {
			return nil, errors.New("use either jsonpath or xpath")
		}
		var err error
		opts.selectValues, err = xpathSelector(config, opts.sensitive)
		if err != nil {
			return nil, err
		}
		delete(p, "xpath")
	}
	if len(p) != 1 {
		return nil, errors.New("expected one predicate operator")
	}
	for op, v := range p {
		switch op {
		case "not", "and", "or":
			if hasFlag || hasExcept || opts.selectValues != nil {
				return nil, errors.New("place predicate options on individual predicates")
			}
			if op == "not" {
				child, err := c.node(v, depth+1)
				if err != nil {
					return nil, err
				}
				return func(in *input) bool { return !child(in) }, nil
			}
			var list []json.RawMessage
			if json.Unmarshal(v, &list) != nil {
				return nil, errors.New("expected logical predicate array")
			}
			return c.group(list, op == "or", depth+1)
		case "deepEquals":
			return c.deepEquals(v, opts)
		case "equals", "contains", "startsWith", "endsWith", "matches", "exists":
			return c.fields(op, v, opts)
		default:
			return nil, fmt.Errorf("unsupported Mountebank predicate %q", op)
		}
	}
	return nil, errors.New("missing predicate")
}

func (c *compiler) fields(op string, raw json.RawMessage, opts options) (check, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) == 0 {
		return nil, errors.New("expected predicate fields")
	}
	var checks []check
	for field, v := range fields {
		var names map[string]json.RawMessage
		switch field {
		case "query", "form", "headers":
			if json.Unmarshal(v, &names) != nil || len(names) == 0 {
				return nil, errors.New("expected named predicate fields")
			}
		case "path", "body", "method", "ip", "requestFrom":
			names = map[string]json.RawMessage{"": v}
		default:
			return nil, fmt.Errorf("unsupported request field %q", field)
		}
		for name, want := range names {
			if field == "headers" && !httpguts.ValidHeaderFieldName(name) || (field == "query" || field == "form") && name == "" {
				return nil, errors.New("invalid predicate field name")
			}
			if opts.selectValues != nil {
				test, err := c.selectedCheck(op, field, name, want, opts)
				if err != nil {
					return nil, err
				}
				checks = append(checks, test)
				continue
			}
			if (field == "body" || name != "") && (want[0] == '{' || field == "body" && want[0] == '[') {
				test, err := c.jsonPredicate(op, want, opts, 0)
				if err != nil {
					return nil, err
				}
				checks = append(checks, func(in *input) bool {
					for _, value := range in.values(field, name, opts.sensitive) {
						if doc, ok := in.document(field, value); ok && test(doc) {
							return true
						}
					}
					return false
				})
				continue
			}
			targets := []json.RawMessage{want}
			if name != "" && op != "exists" && want[0] == '[' {
				if json.Unmarshal(want, &targets) != nil || len(targets) == 0 {
					return nil, errors.New("expected nonempty predicate values")
				}
			}
			for _, target := range targets {
				c.remaining--
				if c.remaining < 0 {
					return nil, errors.New("too many Mountebank predicate values")
				}
				test, err := opts.scalar(op, field, target)
				if err != nil {
					return nil, err
				}
				checks = append(checks, func(in *input) bool {
					values := in.values(field, name, opts.sensitive)
					if len(values) == 0 {
						values = []string{""}
					}
					if op == "exists" && len(values) > 1 && string(target) == "true" {
						return true
					}
					return slices.ContainsFunc(values, test)
				})
			}
		}
	}
	return combine(checks, false), nil
}

func (o options) scalar(op, field string, raw json.RawMessage) (func(string) bool, error) {
	test, err := o.compileScalar(op, field, raw)
	if err != nil || o.except == nil {
		return test, err
	}
	return func(value string) bool { return test(o.strip(value)) }, nil
}

func (o options) compileScalar(op, field string, raw json.RawMessage) (func(string) bool, error) {
	sensitive := o.sensitive
	if op == "exists" {
		var expected *bool
		if json.Unmarshal(raw, &expected) != nil || expected == nil {
			return nil, errors.New("exists requires boolean values")
		}
		return func(v string) bool { return (v != "") == *expected }, nil
	}
	if (field == "path" || field == "method" || field == "ip" || field == "requestFrom") && raw[0] != '"' {
		return nil, errors.New("expected a string request method, path or address")
	}
	want, err := PredicateText(op, raw)
	if err != nil {
		return nil, err
	}
	if field == "method" && op == "equals" && (want == "" || strings.EqualFold(want, "ANY")) {
		return nil, errors.New("expected a concrete method")
	}
	if field == "path" && want == "" && op != "matches" {
		return nil, errors.New("empty path")
	}
	if op == "matches" {
		pattern, err := predicatePattern(want, sensitive)
		if err != nil {
			return nil, err
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, err
		}
		return re.MatchString, nil
	}
	want = o.strip(want)
	compare := strings.EqualFold
	switch op {
	case "equals":
		if !sensitive {
			return func(v string) bool { return strings.EqualFold(v, want) }, nil
		}
		compare = func(a, b string) bool { return a == b }
	case "contains":
		compare = strings.Contains
	case "startsWith":
		compare = strings.HasPrefix
	case "endsWith":
		compare = strings.HasSuffix
	}
	if !sensitive {
		want = strings.ToLower(want)
	}
	return func(v string) bool {
		if !sensitive {
			v = strings.ToLower(v)
		}
		return compare(v, want)
	}, nil
}
