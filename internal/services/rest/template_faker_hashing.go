package rest

// These are synthetic template values. No user data is hashed.
var hashingFakers = map[string]func() string{
	"Hashing.md2":    func() string { return fakerHex(32) },
	"Hashing.md5":    func() string { return fakerHex(32) },
	"Hashing.sha1":   func() string { return fakerHex(40) },
	"Hashing.sha256": func() string { return fakerHex(64) },
	"Hashing.sha384": func() string { return fakerHex(96) },
	"Hashing.sha512": func() string { return fakerHex(128) },
}
