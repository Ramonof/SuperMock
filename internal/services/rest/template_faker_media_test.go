package rest

import (
	"strconv"
	"strings"
	"testing"
)

func TestMediaFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, mediaFakers, map[string]string{
		"Camera":      "brand model brandWithModel",
		"Photography": "iso brand genre lens imageTag aperture shutter camera term",
		"Book":        "title author publisher genre",
		"Music":       "key instrument chord genre",
		"Artist":      "name",
		"RockBand":    "name",
	})
}

func TestMediaFakerCameraPairsAndExposure(t *testing.T) {
	valid := map[string]bool{}
	for _, c := range sampleCameras {
		valid[c.brand+" "+c.model] = true
	}
	for range 100 {
		for _, key := range []string{"Camera.brandWithModel", "Photography.camera"} {
			if value := mediaFakers[key](); !valid[value] {
				t.Fatal("unpaired camera", value)
			}
		}
		for key, prefix := range map[string]string{"Photography.aperture": "f/", "Photography.iso": "", "Photography.shutter": "1/"} {
			value := mediaFakers[key]()
			number, ok := strings.CutPrefix(value, prefix)
			parsed, err := strconv.ParseFloat(number, 64)
			if !ok || err != nil || parsed <= 0 {
				t.Fatal(key, value)
			}
		}
	}
}
