package rest

import (
	"regexp"
	"testing"
)

func TestMedicalFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, medicalFakers, map[string]string{"Medical": "diagnosisCode procedureCode"})
	for key, pattern := range map[string]string{
		"Medical.diagnosisCode": `^[A-Z][0-9]{1,2}(\.[0-9])?$`,
		"Medical.procedureCode": `^[A-HJ-NP-Z0-9]{7}$`,
	} {
		re := regexp.MustCompile(pattern)
		for range 100 {
			if s := medicalFakers[key](); !re.MatchString(s) {
				t.Fatal(key, s)
			}
		}
	}
}
