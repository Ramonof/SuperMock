package rest

import (
	"encoding/json"
	"net"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"strings"
	"testing"
)

func TestTemplateFakerInternetFormats(t *testing.T) {
	for name, pattern := range map[string]string{
		"url": `^https?://[^/ ]+/`, "image": `^https://picsum\.photos/\d+/\d+$`,
		"domainWord": `^[a-z0-9-]+$`, "domainName": `^[a-z0-9-]+\.[a-z]+$`, "domainSuffix": `^[a-z]+$`,
		"httpMethod": `^(HEAD|GET|POST|PUT|PATCH|DELETE|OPTIONS|TRACE|CONNECT)$`,
		"userAgent":  `\S`, "botUserAgentAny": `(?i)bot`, "slug": `^[a-zA-Z]+_[a-zA-Z]+$`,
		"password": `^[[:graph:]]{8,16}$`, "emailAddress": `^.+@.+\..+$`,
		"safeEmailAddress": `^[^ @]+@example\.(com|org|net)$`,
		"uuid":             `^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`,
		"uuidv3":           `^[a-f0-9]{8}-[a-f0-9]{4}-3[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`,
	} {
		got := fakerHTTPValue(t, "Internet."+name)
		if !regexp.MustCompile(pattern).MatchString(got) {
			t.Errorf("%s generated %q", name, got)
		}
	}
	if mac, err := net.ParseMAC(fakerHTTPValue(t, "Internet.macAddress")); err != nil || len(mac) != 6 {
		t.Fatal(mac, err)
	}
	req := httptest.NewRequest("POST", "/", nil)
	data, err := RenderMessageTemplate(`{"port":{{random (jsonPath request.body '$.field')}}}`, req, []byte(`{"field":"Internet.port"}`))
	var result struct{ Port *uint16 }
	if err != nil || json.Unmarshal(data, &result) != nil || result.Port == nil {
		t.Fatalf("invalid numeric port: %s, %v", data, err)
	}
}

func TestTemplateFakerInternetAddresses(t *testing.T) {
	for _, name := range []string{"ipV4Address", "getIpV4Address", "ipV6Address", "getIpV6Address", "privateIpV4Address", "getPrivateIpV4Address", "publicIpV4Address", "getPublicIpV4Address"} {
		ip, err := netip.ParseAddr(fakerHTTPValue(t, "Internet."+name))
		wantIPv6 := strings.Contains(name, "V6")
		if err != nil || ip.Is6() != wantIPv6 {
			t.Fatal(name, ip, err)
		}
		switch {
		case strings.Contains(strings.ToLower(name), "private") && !ip.IsPrivate():
			t.Fatal(name, ip)
		case strings.Contains(strings.ToLower(name), "public") && !fakerRoutableIPv4(ip):
			t.Fatal(name, ip)
		}
	}
	for name, bits := range map[string]int{"ipV4Cidr": 32, "ipV6Cidr": 128} {
		prefix, err := netip.ParsePrefix(fakerHTTPValue(t, "Internet."+name))
		if err != nil || prefix.Addr().BitLen() != bits || prefix.Bits() < 1 || prefix.Bits() >= bits {
			t.Fatal(name, prefix, err)
		}
	}
	for _, s := range []string{"0.1.2.3", "127.0.0.1", "172.31.45.6", "169.254.1.1", "192.0.2.20", "100.127.255.255", "198.19.1.2", "203.0.113.1", "239.1.2.3", "245.1.2.3", "255.255.255.255"} {
		if fakerRoutableIPv4(netip.MustParseAddr(s)) {
			t.Errorf("%s classified as public", s)
		}
	}
	if !fakerRoutableIPv4(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("public address rejected")
	}
}
