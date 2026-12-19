package rest

import (
	"mime"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

var (
	fakerLinux   = fakerChoice("Ubuntu", "Debian", "Fedora", "Arch Linux", "Linux Mint", "openSUSE")
	fakerMacOS   = fakerChoice("macOS Sonoma", "macOS Ventura", "macOS Monterey", "macOS Big Sur")
	fakerWindows = fakerChoice("Windows 11", "Windows 10", "Windows 8.1", "Windows 7")
)

var technologyFakers = map[string]func() string{
	"App.name":          gofakeit.AppName,
	"App.version":       gofakeit.AppVersion,
	"App.author":        gofakeit.AppAuthor,
	"Computer.type":     fakerChoice("Desktop", "Laptop", "Server", "Tablet", "Workstation"),
	"Computer.platform": fakerChoice("x86", "x86_64", "ARM", "AArch64", "RISC-V", "PowerPC"),
	"Computer.linux":    fakerLinux,
	"Computer.macos":    fakerMacOS,
	"Computer.windows":  fakerWindows,
	"Computer.operatingSystem": func() string {
		generators := [...]func() string{fakerLinux, fakerMacOS, fakerWindows}
		return generators[gofakeit.Number(0, len(generators)-1)]()
	},
	"File.fileName":               func() string { return strings.ToLower(gofakeit.LetterN(10)) + "." + gofakeit.FileExtension() },
	"File.extension":              gofakeit.FileExtension,
	"File.mimeType":               fakerMimeType,
	"ProgrammingLanguage.name":    gofakeit.ProgrammingLanguage,
	"ProgrammingLanguage.creator": fakerChoice("Ken Thompson", "Grace Hopper", "Dennis Ritchie", "Guido van Rossum", "James Gosling", "Yukihiro Matsumoto", "Bjarne Stroustrup", "John McCarthy", "Brendan Eich"),
	"Hacker.noun":                 gofakeit.HackerNoun,
	"Hacker.ingverb":              gofakeit.HackeringVerb,
	"Hacker.adjective":            gofakeit.HackerAdjective,
	"Hacker.verb":                 gofakeit.HackerVerb,
	"Hacker.abbreviation":         gofakeit.HackerAbbreviation,
}

// Some entries in the upstream dictionary include a parenthesized comment.
// Keep the MIME token only, without exposing prose as part of a header value.
func fakerMimeType() string {
	for range 8 {
		raw, _, _ := strings.Cut(gofakeit.FileMimeType(), " (")
		if media, _, err := mime.ParseMediaType(raw); err == nil && strings.Contains(media, "/") {
			return media
		}
	}
	return "application/octet-stream"
}
