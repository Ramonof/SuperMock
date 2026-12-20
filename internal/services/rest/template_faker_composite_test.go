package rest

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestCompositeFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, compositeFakers, map[string]string{
		"SlackEmoji": "emoji", "Superhero": "name", "Avatar": "image", "StarWars": "callSign",
		"Minecraft": "tileItemName", "Hearthstone": "standardRank wildRank",
	})
	var data map[string][]string
	if err := json.Unmarshal(fakerEnglishJSON, &data); err != nil {
		t.Fatal(err)
	}
	var emojis []string
	for k, v := range data {
		if strings.HasPrefix(k, "SlackEmoji.") {
			emojis = append(emojis, v...)
		}
	}
	for range 100 {
		value := compositeFakers["Minecraft.tileItemName"]()
		if !slices.Contains(data["Minecraft.tileName"], value) && !slices.Contains(data["Minecraft.itemName"], value) {
			t.Fatal(value)
		}
		if s := compositeFakers["SlackEmoji.emoji"](); !slices.Contains(emojis, s) {
			t.Fatal(s)
		}
		if s := compositeFakers["Superhero.name"](); strings.Contains(s, "#{") {
			t.Fatal(s)
		}
		n, err := strconv.Atoi(fakerHTTPValue(t, "Hearthstone.battlegroundsScore"))
		if err != nil || n < 0 || n > 16000 {
			t.Fatalf("score %d: %v", n, err)
		}
		for _, field := range []string{"standardRank", "wildRank"} {
			rank, number, _ := strings.Cut(compositeFakers["Hearthstone."+field](), " ")
			n, err := strconv.Atoi(number)
			if err != nil || n < 1 || n > 65000 || rank != "Legend" && n > 10 {
				t.Fatalf("rank %s %s", rank, number)
			}
		}
	}
	for field, pattern := range map[string]string{"Avatar.image": `^https://robohash\.org/[a-z]{8}\.png$`, "StarWars.callSign": `^[A-Za-z]+ (Leader|[0-9])$`} {
		if s := fakerHTTPValue(t, field); !regexp.MustCompile(pattern).MatchString(s) {
			t.Fatal(s)
		}
	}
}
