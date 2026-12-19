package rest

import "github.com/brianvoe/gofakeit/v7"

type cameraModel struct{ brand, model string }

var sampleCameras = []cameraModel{
	{"Canon", "EOS R5"}, {"Canon", "EOS 5D Mark IV"}, {"Nikon", "Z 6II"}, {"Nikon", "D850"},
	{"Sony", "Alpha 7 IV"}, {"Fujifilm", "X-T5"}, {"Leica", "M11"}, {"Panasonic", "Lumix S5"},
	{"Olympus", "OM-D E-M1 Mark III"}, {"Pentax", "K-1 Mark II"}, {"Ricoh", "GR III"},
}

func sampleCamera() cameraModel { return sampleCameras[gofakeit.Number(0, len(sampleCameras)-1)] }
func fullCameraName() string    { c := sampleCamera(); return c.brand + " " + c.model }

var mediaFakers = map[string]func() string{
	"Camera.brand":          func() string { return sampleCamera().brand },
	"Camera.model":          func() string { return sampleCamera().model },
	"Camera.brandWithModel": fullCameraName,
	"Photography.camera":    fullCameraName,
	"Photography.brand":     func() string { return sampleCamera().brand },
	"Photography.iso":       fakerChoice("50", "100", "200", "400", "800", "1600", "3200", "6400", "12800"),
	"Photography.genre":     fakerChoice("portrait", "street", "landscape", "macro", "wildlife", "architecture", "documentary", "fashion", "still life"),
	"Photography.lens":      fakerChoice("24mm f/1.4", "50mm f/1.8", "85mm f/1.4", "100mm f/2.8 Macro", "24-70mm f/2.8", "70-200mm f/4"),
	"Photography.imageTag":  fakerChoice("sunset", "mountains", "urban", "minimalism", "travel", "ocean", "forest", "reflection", "nature"),
	"Photography.aperture":  fakerChoice("f/1.4", "f/1.8", "f/2", "f/2.8", "f/4", "f/5.6", "f/8", "f/11", "f/16", "f/22"),
	"Photography.shutter":   fakerChoice("1/15", "1/30", "1/60", "1/125", "1/250", "1/500", "1/1000", "1/2000", "1/4000"),
	"Photography.term":      fakerChoice("exposure", "depth of field", "bokeh", "focal length", "dynamic range", "white balance", "backlighting", "vignetting"),
	"Book.title":            gofakeit.BookTitle,
	"Book.author":           gofakeit.BookAuthor,
	"Book.genre":            gofakeit.BookGenre,
	"Book.publisher":        fakerChoice("Riverbank Books", "Red Kite Press", "Hilltop Publishing", "Hazelwood Editions", "Atlas House", "Paper Trail Press"),
	"Music.key":             fakerChoice("C", "C#", "D", "Eb", "E", "F", "F#", "G", "Ab", "A", "Bb", "B"),
	"Music.instrument":      fakerChoice("cello", "violin", "trumpet", "tuba", "oboe", "harp", "piano", "guitar", "drums", "saxophone", "clarinet"),
	"Music.chord":           fakerChoice("Cmaj7", "Dm7", "Em", "F", "G7", "Am", "Bdim", "Bb", "F#m", "Abmaj7", "Dsus4"),
	"Music.genre":           gofakeit.SongGenre,
	"Artist.name":           fakerChoice("Claude Monet", "Frida Kahlo", "Georgia O'Keeffe", "Paul Klee", "Vincent van Gogh", "Katsushika Hokusai", "Berthe Morisot", "Artemisia Gentileschi"),
	"RockBand.name":         fakerChoice("Queen", "The Beatles", "Led Zeppelin", "Pink Floyd", "Nirvana", "Radiohead", "The Rolling Stones", "The Who", "Foo Fighters"),
}
