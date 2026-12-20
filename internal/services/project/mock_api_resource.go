package project

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
)

// The management request may have come through a proxy or an untrusted Host.
// Only the installation's explicit public origin can supply a scheme and port.
func mockOrigin(raw, suffix string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	invalid := errors.New("invalid SUPERMOCK_MOCK_ORIGIN")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil ||
		u.Hostname() == "" || strings.HasSuffix(u.Host, ":") || strings.ContainsAny(raw, "?#%") ||
		(u.Path != "" && u.Path != "/") {
		return nil, invalid
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return nil, invalid
		}
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) == nil {
		if len(host) > 253 || strings.HasSuffix(host, suffix) || strings.ContainsAny(u.Host, "[]") {
			return nil, invalid
		}
		for _, part := range strings.Split(host, ".") {
			if !models.ValidMockLabel(part) {
				return nil, invalid
			}
		}
	}
	u.Path = ""
	return u, nil
}

type mockAPIResource struct {
	models.MockAPI
	MockHost             string         `json:"mockHost,omitempty"`
	AvailableHosts       []servingHost  `json:"availableMockHosts,omitempty"`
	AdminSecurityEnabled bool           `json:"adminSecurityEnabled"`
	Links                map[string]any `json:"links"`
	BaseURL              string         `json:"baseUrl,omitempty"`
	Domains              []string       `json:"domains"`
	DomainNames          []mockDomain   `json:"domainNames"`
}
type mockDomain struct {
	DomainName string    `json:"domainName"`
	Subdomain  string    `json:"editableSubdomainPart"`
	URLs       []mockURL `json:"urls"`
}
type mockURL struct {
	URL string `json:"url"`
}

func (h mockHosts) resource(api models.MockAPI) mockAPIResource {
	id := strconv.Itoa(api.ID)
	self := "/api/v1/mock-apis/" + id
	item := mockAPIResource{MockAPI: api, AdminSecurityEnabled: true,
		Links: map[string]any{"self": self}, Domains: []string{}, DomainNames: []mockDomain{}}
	for _, resource := range []string{"mappings", "requests", "scenarios", "imports"} {
		item.Links[resource] = self + "/" + resource
	}
	recordings := map[string]string{}
	for _, action := range []string{"start", "stop", "status", "snapshot"} {
		recordings[action] = self + "/recordings/" + action
	}
	item.Links["recordings"] = recordings
	if api.Host == "" {
		if h.origin != nil {
			item.BaseURL = h.origin.String() + "/projects/" + id
		}
		return item
	}
	domain := mockDomain{DomainName: api.Host, Subdomain: api.Hostname, URLs: []mockURL{}}
	if h.origin != nil {
		base := *h.origin
		base.Host = api.Host
		if port := h.origin.Port(); port != "" {
			base.Host = net.JoinHostPort(api.Host, port)
		}
		item.BaseURL = base.String()
		domain.URLs = append(domain.URLs, mockURL{item.BaseURL})
	}
	item.Domains = append(item.Domains, api.Host)
	item.DomainNames = append(item.DomainNames, domain)
	return item
}
