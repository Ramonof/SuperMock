package rest

import "testing"

func TestMountebankRegexEscapes(t *testing.T) {
	const rule = `{"matches":{"body":"^\\u041A\\s+[\\S]+\\u002e$"}}`
	for _, predicate := range []string{rule, `{"or":[` + rule + `,{"equals":{"method":"GET"}}]}`} {
		checkMBPredicate(t, predicate, []mbPredicateCase{
			{"", "к\u00a0чай.", 201}, {"", "К\u2028🍵.", 201},
			{"", "К\u0085чай.", 404}, {"", "К чай?", 404}, {"", "К ч\u2009ай.", 404},
		})
	}
	checkMBPredicate(t, `{"equals":{"body":"book"},"except":"[\\u002d\\s]+"}`, []mbPredicateCase{
		{"", "bo-\ufeffok", 201}, {"", "bo\u200bok", 404},
	})
	rejectMBPredicates(t, `{"matches":{"body":"\\uD800"}}`, `{"equals":{"body":"x"},"except":"\\uxyz"}`)
	const source = `{"protocol":"http","stubs":[{"responses":[{"is":{"body":"KEY[1]"},"behaviors":[
		{"copy":{"from":"body","into":"KEY","using":{"method":"regex","selector":"^id\\u003a\\s*(\\S+)"}}}
	]}]}]}`
	out := serveMBCopy(t, source, "/copy", "id:\u00a0чай\u2009other", nil)
	if out.Code != 200 || out.Body.String() != "чай" {
		t.Fatal(out.Code, out.Body.String())
	}
}
