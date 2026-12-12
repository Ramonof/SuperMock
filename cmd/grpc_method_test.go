package app

import "testing"

func TestParseRPCMethod(t *testing.T) {
	for _, tc := range []struct {
		input, service, method string
		wantErr                bool
	}{
		{"/example.v1.Greeter/SayHello", "example.v1.Greeter", "SayHello", false},
		{"Greeter/SayHello", "Greeter", "SayHello", false},
		{"/Greeter/", "", "", true},
		{"Greeter", "", "", true},
		{"//Greeter/SayHello", "", "", true},
		{"Greeter/Say/Hello", "", "", true},
	} {
		service, method, err := parseRPCMethod(tc.input)
		if (err != nil) != tc.wantErr {
			t.Errorf("parseRPCMethod(%q) error=%v", tc.input, err)
			continue
		}
		if service != tc.service || method != tc.method {
			t.Errorf("parseRPCMethod(%q)=(%q,%q), want (%q,%q)", tc.input, service, method, tc.service, tc.method)
		}
	}
}
