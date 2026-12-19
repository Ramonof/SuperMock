package rest

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

type directoryPage struct {
	path, filter  string
	number, limit int
}

func parseDirectoryPage(u *url.URL) (directoryPage, error) {
	var p directoryPage
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return p, errors.New("invalid query")
	}
	// Without pagination parameters preserve the original array response.
	if !q.Has("q") && !q.Has("page") && !q.Has("limit") {
		return p, nil
	}
	p = directoryPage{path: u.EscapedPath(), filter: q.Get("q"), number: 1, limit: 20}
	if q.Has("limit") {
		p.limit, _ = strconv.Atoi(q.Get("limit"))
	}
	if q.Has("page") {
		p.number, _ = strconv.Atoi(q.Get("page"))
	}
	if len(q["q"]) > 1 || len(q["page"]) > 1 || len(q["limit"]) > 1 ||
		len(p.filter) > 512 || !utf8.ValidString(p.filter) || strings.ContainsRune(p.filter, 0) ||
		p.limit < 1 || p.limit > 100 || p.number < 1 || p.number > 1000000 {
		return p, errors.New("invalid filter, page (1-1000000) or limit (1-100)")
	}
	return p, nil
}

func (p directoryPage) offset() int { return (p.number - 1) * p.limit }

func (p directoryPage) link(number int) string {
	params := url.Values{"page": {strconv.Itoa(number)}, "limit": {strconv.Itoa(p.limit)}}
	if p.filter != "" {
		params.Set("q", p.filter)
	}
	return p.path + "?" + params.Encode()
}

func directoryResult[T any](p directoryPage, key string, entries []T, total int) any {
	if p.limit == 0 {
		return entries
	}
	pages := (total + p.limit - 1) / p.limit
	start, end := 0, 0
	if len(entries) > 0 {
		start, end = p.offset()+1, p.offset()+len(entries)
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
