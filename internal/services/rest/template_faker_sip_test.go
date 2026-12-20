package rest

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestSIPFakerWireMockRoundTrip(t *testing.T) {
	address := regexp.MustCompile(`^<sip:[a-z]+@([0-9]{1,3}\.){3}[0-9]{1,3}:[1-9][0-9]{3}>$`)
	if s := fakerHTTPValue(t, "Sip.nameAddress"); !address.MatchString(s) {
		t.Fatal(s)
	}
	for i, kind := range []string{"provisional", "success", "redirect", "clientError", "serverError", "globalError"} {
		code, err := strconv.Atoi(fakerHTTPValue(t, "Sip."+kind+"ResponseCode"))
		if err != nil || code/100 != i+1 {
			t.Fatalf("%s: %d, %v", kind, code, err)
		}
	}
	for range 40 {
		rtp, err := strconv.Atoi(fakerHTTPValue(t, "Sip.rtpPort"))
		if err != nil || rtp < 40000 || rtp > 50000 || rtp%2 != 0 {
			t.Fatal(rtp, err)
		}
		port, err := strconv.Atoi(fakerHTTPValue(t, "Sip.messagingPort"))
		if err != nil || port < 1000 || port > 9999 {
			t.Fatal(port, err)
		}
	}
}

func TestSIPFakerSDPBytes(t *testing.T) {
	var bytes []byte
	raw := fakerHTTPValue(t, "Sip.bodyBytes")
	if !strings.HasPrefix(raw, "[") {
		t.Fatal(raw)
	}
	if err := json.Unmarshal([]byte(raw), &bytes); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{string(bytes), fakerHTTPValue(t, "Sip.bodyString")} {
		lines := strings.Split(body, "\n")
		if len(lines) != 7 || lines[0] != "v=0" || !strings.HasPrefix(lines[1], "o=") || lines[2] != "s=-" || !strings.HasPrefix(lines[3], "c=IN IP4 ") || lines[4] != "t=0 0" || !strings.HasPrefix(lines[5], "m=audio ") || lines[6] != "a=rtpmap:0 PCMU/8000" {
			t.Fatal(body)
		}
	}
	value, size := fakerSDPBytes()
	data, err := json.Marshal(value)
	if err != nil || len(data) != size {
		t.Fatalf("size %d vs %d: %v", size, len(data), err)
	}
}
