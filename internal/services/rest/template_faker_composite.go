package rest

import (
	"strconv"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

var compositeFakers = map[string]func() string{
	"SlackEmoji.emoji": func() string {
		field := gofakeit.RandomString([]string{"people", "nature", "foodAndDrink", "celebration", "activity", "travelAndPlaces", "objectsAndSymbols", "custom"})
		return dictionaryFakers["SlackEmoji."+field]()
	},
	"Superhero.name": func() string {
		parts := []string{dictionaryFakers["Superhero.descriptor"]()}
		if gofakeit.Bool() {
			parts = append([]string{dictionaryFakers["Superhero.prefix"]()}, parts...)
		}
		if gofakeit.Bool() {
			parts = append(parts, dictionaryFakers["Superhero.suffix"]())
		}
		return strings.Join(parts, " ")
	},
	"Avatar.image": func() string { return "https://robohash.org/" + strings.ToLower(gofakeit.LetterN(8)) + ".png" },
	"StarWars.callSign": func() string {
		squad := gofakeit.RandomString([]string{"Rogue", "Red", "Gray", "Green", "Blue", "Gold", "Black", "Yellow", "Phoenix"})
		if gofakeit.Bool() {
			return squad + " Leader"
		}
		return squad + " " + gofakeit.DigitN(1)
	},
	"Hearthstone.standardRank": fakerCardRank,
	"Hearthstone.wildRank":     fakerCardRank,
	"Minecraft.tileItemName": func() string {
		if gofakeit.Bool() {
			return dictionaryFakers["Minecraft.tileName"]()
		}
		return dictionaryFakers["Minecraft.itemName"]()
	},
}

func fakerCardRank() string {
	rank := gofakeit.RandomString([]string{"Legend", "Diamond", "Platinum", "Gold", "Silver", "Bronze"})
	limit := 10
	if rank == "Legend" {
		limit = 65000
	}
	return rank + " " + strconv.Itoa(gofakeit.Number(1, limit))
}
