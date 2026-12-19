package rest

import (
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

func fakerLowercase(n uint) string { return strings.ToLower(gofakeit.LetterN(n)) }

var textFakers = map[string]func() string{
	"Lorem.word":              gofakeit.LoremIpsumWord,
	"Lorem.character":         func() string { return fakerLowercase(1) },
	"Lorem.characters":        func() string { return fakerLowercase(255) },
	"Lorem.sentence":          func() string { return gofakeit.LoremIpsumSentence(gofakeit.Number(3, 9)) },
	"Lorem.paragraph":         func() string { return gofakeit.LoremIpsumParagraph(1, 3, gofakeit.Number(3, 9), " ") },
	"Text.character":          func() string { return gofakeit.LetterN(1) },
	"Text.lowercaseCharacter": func() string { return fakerLowercase(1) },
	"Text.uppercaseCharacter": func() string { return strings.ToUpper(gofakeit.LetterN(1)) },
	"Text.text":               func() string { return fakerLowercase(uint(gofakeit.Number(20, 80))) },
	"Hipster.word":            gofakeit.HipsterWord,
	"Coin.flip":               gofakeit.FlipACoin,
	"Hobby.activity":          gofakeit.Hobby,
}

// Keep list and Boolean values typed for JSON, conditions and nested helpers.
func fakerWords() (any, int) {
	words := make([]any, 3)
	size := 2 // brackets
	for i := range words {
		word := gofakeit.LoremIpsumWord()
		words[i] = word
		size += len(word) + 2
		if i != 0 {
			size++
		}
	}
	return words, size
}

func fakerBool() (any, int) {
	if gofakeit.Bool() {
		return true, 4
	}
	return false, 5
}
