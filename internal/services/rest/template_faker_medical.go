package rest

import "github.com/brianvoe/gofakeit/v7"

// These reproduce the provider's masks, without selecting clinical records.
var medicalFakers = map[string]func() string{
	"Medical.diagnosisCode": func() string {
		code := string(byte('A'+gofakeit.Number(0, 25))) + gofakeit.DigitN(uint(gofakeit.Number(1, 2)))
		if gofakeit.Bool() {
			code += "." + gofakeit.DigitN(1)
		}
		return code
	},
	"Medical.procedureCode": func() string {
		const alphabet = "0123456789ABCDEFGHJKLMNPQRSTUVWXYZ"
		var code [7]byte
		for i := range code {
			code[i] = alphabet[gofakeit.Number(0, len(alphabet)-1)]
		}
		return string(code[:])
	},
}
