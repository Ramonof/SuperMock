package rest

import (
	"net/url"
	"strings"

	"SuperStub/internal/domain/models"
)

type requestTarget struct{ path, full string }

func projectRequestTarget(u *url.URL, projectID string) requestTarget {
	escaped := u.EscapedPath()
	prefix := "/projects/" + projectID + "/"
	path := "/"
	if len(u.Path) >= len(prefix) {
		if rest, ok := strings.CutPrefix(escaped, prefix); ok {
			path += rest
		} else {
			// The routing prefix itself can contain percent-encoded bytes.
			i := 0
			for range len(prefix) {
				if escaped[i] == '%' {
					i += 3
				} else {
					i++
				}
			}
			path += escaped[i:]
		}
	}
	full := path
	if u.ForceQuery || u.RawQuery != "" {
		full += "?" + u.RawQuery
	}
	return requestTarget{path: path, full: full}
}

func matchesStubURL(stub models.RestStub, path string, target requestTarget) bool {
	if rule := stub.URLCondition(); rule != nil {
		return rule.Accepts(target.path, target.full)
	}
	return matchesPath(stub.Path, path)
}

func stubPathSpecificity(stub models.RestStub) int {
	if rule := stub.URLCondition(); rule != nil {
		if rule.PathTemplate != nil {
			return rule.PathTemplate.LiteralSegments()
		}
		if rule.EqualTo == "" {
			return -1
		}
		path, _, _ := strings.Cut(rule.EqualTo, "?")
		// Account for escaped slashes when comparing to decoded legacy paths.
		decoded, _ := url.PathUnescape(path)
		return 1 + strings.Count(decoded, "/")
	}
	if stub.Path == anyURL {
		return -2
	}
	return pathSpecificity(stub.Path)
}
