package main

import "testing"

var propertyPatterns = []patternCase{
	{`\p{IsCyrillic}+\p{sc=Latn}`, []string{"ЧайZ", "Ёa"}, []string{"Чай", "ЯЯ", "αb"}},
	{`[\p{IsLatin}&&\p{gc=Lu}]+`, []string{"CAFÉ", "Å"}, []string{"Été", "Я", "123"}},
	{`\p{InGreek}+`, []string{"Ω", "Αβ"}, []string{"Я", "a"}},
	{`\p{Alpha}\p{Alnum}+\p{XDigit}`, []string{"xyzA", "a99"}, []string{"ё12", "aβ9", "abcZ"}},
	{`\p{javaLetter}\p{javaDigit}\P{IsWhite_Space}`, []string{"Ж５a", "猫3!"}, []string{"a9 ", "a₄x"}},
	{`\p{IsAlphabetic}\p{javaMirrored}\p{javaWhitespace}`, []string{"猫(\t", "ß>\u2003"}, []string{"aB ", "x(\u00a0"}},
}

func TestPlaybackJavaProperties(t *testing.T)         { checkRunnerPatterns(t, false, propertyPatterns) }
func TestRunnerExtensionsJavaProperties(t *testing.T) { checkRunnerPatterns(t, true, propertyPatterns) }
