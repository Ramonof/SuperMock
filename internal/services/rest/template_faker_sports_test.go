package rest

import (
	"strings"
	"testing"
)

func TestSportsFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, sportsFakers, map[string]string{
		"Team":            "state creature name sport",
		"Baseball":        "positions players teams coaches",
		"Basketball":      "positions players teams coaches",
		"Cricket":         "formats players teams tournaments",
		"EnglandFootBall": "team league",
		"Football":        "positions players teams coaches competitions",
		"Formula1":        "team driver circuit grandPrix",
		"Volleyball":      "position team player coach formation",
	})
}

func TestSportsFakerFormats(t *testing.T) {
	for range 100 {
		if team := sportsFakers["Team.name"](); len(strings.Fields(team)) < 2 {
			t.Fatal(team)
		}
		if race := sportsFakers["Formula1.grandPrix"](); !strings.HasSuffix(race, " Grand Prix") {
			t.Fatal(race)
		}
		switch formation := sportsFakers["Volleyball.formation"](); formation {
		case "4-2", "5-1", "6-2":
		default:
			t.Fatal(formation)
		}
	}
}
