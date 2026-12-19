package directory

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Page struct {
	path   string
	params url.Values
	number int
	Filter string
	Limit  int
}

func Parse(u *url.URL) (Page, error) {
	return parse(u, false, nil)
}

// Paginated always returns a page, including for requests without a query.
// Only known extra filters should be carried into navigation links.
func Paginated(u *url.URL, preserve ...string) (Page, error) {
	return parse(u, true, preserve)
}

func parse(u *url.URL, always bool, preserve []string) (Page, error) {
	var p Page
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return p, errors.New("invalid query")
	}
	// Without pagination parameters preserve the original array response.
	if !always && !q.Has("q") && !q.Has("page") && !q.Has("limit") {
		return p, nil
	}
	p = Page{path: u.EscapedPath(), Filter: q.Get("q"), number: 1, Limit: 20}
	p.params = url.Values{}
	for _, key := range preserve {
		if len(q[key]) > 1 {
			return p, errors.New("duplicate filter")
		}
		if q.Has(key) {
			p.params.Set(key, q.Get(key))
		}
	}
	if q.Has("limit") {
		p.Limit, _ = strconv.Atoi(q.Get("limit"))
	}
	if q.Has("page") {
		p.number, _ = strconv.Atoi(q.Get("page"))
	}
	if len(q["q"]) > 1 || len(q["page"]) > 1 || len(q["limit"]) > 1 ||
		len(p.Filter) > 512 || !utf8.ValidString(p.Filter) || strings.ContainsRune(p.Filter, 0) ||
		p.Limit < 1 || p.Limit > 100 || p.number < 1 || p.number > 1000000 {
		return p, errors.New("invalid filter, page (1-1000000) or limit (1-100)")
	}
	return p, nil
}

func (p Page) Offset() int { return (p.number - 1) * p.Limit }

func (p Page) link(number int) string {
	params := url.Values{"page": {strconv.Itoa(number)}, "limit": {strconv.Itoa(p.Limit)}}
	for key, values := range p.params {
		params[key] = values
	}
	if p.Filter != "" {
		params.Set("q", p.Filter)
	}
	return p.path + "?" + params.Encode()
}

func Result[T any](p Page, key string, entries []T, total int) any {
	if p.Limit == 0 {
		return entries
	}
	pages := (total + p.Limit - 1) / p.Limit
	start, end := 0, 0
	if len(entries) > 0 {
		start, end = p.Offset()+1, p.Offset()+len(entries)
	}
	links := map[string]string{"self": p.link(p.number)}
	if p.number > 1 {
		links["previous"] = p.link(p.number - 1)
	}
	if p.number < pages {
		links["next"] = p.link(p.number + 1)
	}
	return map[string]any{key: entries, "links": links, "meta": map[string]int{
		"page": p.number, "totalPages": pages, "start": start, "end": end, "total": total,
	}}
}
