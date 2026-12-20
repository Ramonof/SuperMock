package rest

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode"
)

func TestDictionaryFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, dictionaryFakers, map[string]string{
		"Ancient":                     "god primordial titan hero",
		"Barcode":                     "type",
		"BloodType":                   "aboTypes rhTypes pTypes bloodGroup",
		"Business":                    "creditCardType",
		"Cannabis":                    "types strains terpenes categories buzzwords brands cannabinoidAbbreviations cannabinoids medicalUses healthBenefits",
		"Chiquito":                    "terms sentences jokes expressions",
		"Code":                        "asin",
		"Community":                   "quote character",
		"Cosmere":                     "aons shards surges metals heralds sprens shardWorlds knightsRadiant allomancers feruchemists",
		"CryptoCoin":                  "coin",
		"CultureSeries":               "books civs planets cultureShips cultureShipClasses cultureShipClassAbvs",
		"DcComics":                    "name hero heroine villain title",
		"Demographic":                 "race demonym sex educationalAttainment maritalStatus",
		"Disease":                     "ophthalmologyAndOtorhinolaryngology neurology surgery internalDisease paediatrics gynecologyAndObstetrics dermatolory",
		"Dog":                         "name size breed sound memePhrase age coatLength gender",
		"Drone":                       "name iso batteryType photoFormat videoFormat maxShutterSpeed minShutterSpeed shutterSpeedUnits",
		"DungeonsAndDragons":          "alignments cities klasses languages monsters races backgrounds meleeWeapons rangedWeapons",
		"EldenRing":                   "location weapon skill spell npc",
		"Emoji":                       "cat smiley",
		"FamousLastWords":             "lastWords",
		"Finance":                     "nyseTicker nasdaqTicker stockMarket",
		"FreshPrinceOfBelAir":         "characters quotes celebrities",
		"FunnyName":                   "name",
		"Gender":                      "types binaryTypes shortBinaryTypes",
		"GratefulDead":                "players songs",
		"GreekPhilosopher":            "name quote",
		"Hololive":                    "talent",
		"Kpop":                        "iGroups iiGroups iiiGroups girlGroups boyBands solo",
		"Matz":                        "quote",
		"Mbti":                        "name type personage merit weakness characteristic",
		"Medical":                     "symptoms medicineName diseaseName hospitalName",
		"Military":                    "armyRank navyRank marinesRank airForceRank dodPaygrade",
		"Mood":                        "feeling emotion tone",
		"NatoPhoneticAlphabet":        "codeWord",
		"Nigeria":                     "name places schools food celebrities",
		"Relationship":                "parent inLaw spouse sibling",
		"Robin":                       "quote",
		"Shakespeare":                 "hamletQuote asYouLikeItQuote kingRichardIIIQuote romeoAndJulietQuote",
		"Sip":                         "method contentType provisionalResponsePhrase successResponsePhrase redirectResponsePhrase clientErrorResponsePhrase serverErrorResponsePhrase globalErrorResponsePhrase",
		"SlackEmoji":                  "people nature custom activity foodAndDrink celebration travelAndPlaces objectsAndSymbols",
		"Stock":                       "nsdqSymbol nyseSymbol",
		"Superhero":                   "prefix suffix descriptor power",
		"Tron":                        "location quote character game tagline vehicle alternateCharacterSpelling",
		"Twitter":                     "userName userId",
		"Verb":                        "base ingForm past pastParticiple simplePresent",
		"Yoda":                        "quote",
		"Tea":                         "type variety",
		"AquaTeenHungerForce":         "character",
		"Babylon5":                    "quote character",
		"BackToTheFuture":             "quote date character",
		"BigBangTheory":               "quote character",
		"BojackHorseman":              "characters quotes tongueTwisters",
		"BossaNova":                   "artist song",
		"BreakingBad":                 "character episode",
		"BrooklynNineNine":            "characters quotes",
		"Buffy":                       "characters quotes bigBads episodes celebrities",
		"ChuckNorris":                 "fact",
		"DarkSoul":                    "classes stats covenants shield",
		"Departed":                    "quote character actor",
		"DetectiveConan":              "characters gadgets vehicles",
		"DoctorWho":                   "quote character species actor villain doctor catchPhrase",
		"Doraemon":                    "location character gadget",
		"DragonBall":                  "character",
		"DumbAndDumber":               "quote character actor",
		"Dune":                        "quote character title planet saying",
		"FamilyGuy":                   "location quote character",
		"FinalSpace":                  "quote character vehicle",
		"Friends":                     "location quote character",
		"FullmetalAlchemist":          "country character city",
		"GameOfThrones":               "quote character city house dragon",
		"Ghostbusters":                "quote character actor",
		"HarryPotter":                 "location quote character spell book house",
		"HeyArnold":                   "locations characters quotes",
		"HitchhikersGuideToTheGalaxy": "location quote character species planet starship marvinQuote",
		"Hobbit":                      "location quote character thorinsCompany",
		"HowIMetYourMother":           "quote character highFive catchPhrase",
		"Kaamelott":                   "quote character",
		"Lebowski":                    "quote character actor",
		"LordOfTheRings":              "location character",
		"MoneyHeist":                  "quote character heist",
		"Movie":                       "quote",
		"OnePiece":                    "location quote character sea island akumasNoMi",
		"OscarMovie":                  "quote getYear character actor getChoice movieName releaseDate",
		"Pokemon":                     "name type location move",
		"PrincessBride":               "quote character",
		"ResidentEvil":                "location character equipment creature biologicalAgent",
		"RickAndMorty":                "location quote character",
		"RuPaulDragRace":              "quote queen",
		"Seinfeld":                    "quote character business",
		"Simpsons":                    "location quote character",
		"StarTrek":                    "location character species villain klingon",
		"StarWars":                    "character species planets quotes vehicles droids alternateCharacterSpelling wookieWords",
		"StudioGhibli":                "quote character movie",
		"TheItCrowd":                  "characters quotes actors emails",
		"TwinPeaks":                   "location quote character",
		"Witcher":                     "location sign quote character witcher school monster potion book",
		"Battlefield1":                "map classes weapon vehicle faction",
		"ClashOfClans":                "troop rank defensiveBuilding",
		"Control":                     "location quote character hiss theBoard objectOfPower alteredItem alteredWorldEvent",
		"ElderScrolls":                "quote lastName region race creature firstName city dragon",
		"Esports":                     "event game team player league",
		"Fallout":                     "location quote character faction",
		"Hearthstone":                 "mainProfession mainCharacter mainPattern",
		"HeroesOfTheStorm":            "quote hero heroClass battleground",
		"LeagueOfLegends":             "location quote rank champion masteries summonerSpell",
		"MassEffect":                  "quote character planet specie cluster",
		"Minecraft":                   "itemName tileName entityName animalName monsterName",
		"Overwatch":                   "location quote hero",
		"SoulKnight":                  "characters buffs statues weapons bosses enemies",
		"StarCraft":                   "unit character planet building",
		"SuperMario":                  "locations games characters",
		"Touhou":                      "trackName gameName characterName characterFirstName characterLastName",
		"Zelda":                       "character game",
	})
}

func TestFakerDictionaryEntries(t *testing.T) {
	var data map[string][]string
	if err := json.Unmarshal(fakerEnglishJSON, &data); err != nil {
		t.Fatal(err)
	}
	for key, values := range data {
		seen := make(map[string]bool)
		for _, s := range values {
			if seen[s] || strings.TrimSpace(s) != s || s == "" || strings.IndexFunc(s, unicode.IsControl) >= 0 || strings.Contains(s, "#{") || strings.Contains(s, "{{") || strings.Contains(s, "##") {
				t.Errorf("%s: invalid or duplicate value %q", key, s)
			}
			seen[s] = true
		}
		if !seen[fakerHTTPValue(t, key)] {
			t.Errorf("%s: response outside dictionary", key)
		}
	}
}
