package main

import "testing"

var boundaryPatterns = []patternCase{
	{`\b.+\b`, []string{"чай", "茶", "٣", "𐐀", "e\u0301\u0301", "_"}, []string{"😀", "\u0301", "_\u0301", "a\u200c", "𐐀\u0301"}},
	{`\B.+\B`, []string{"😀", "\u0301", "‿", "…чай!"}, []string{"١", "ё", "a\u0301"}},
	{`.\B.`, []string{"猫茶", "а7", "а\u0301", "😀?"}, []string{"猫!", "_\u0301", "а\u200c"}},
	{`(?U)\b.+\b`, []string{"𐐀\u0301", "‿", "\u0301", "a\u200c"}, []string{"😀", ".a"}},
	{`\B(?U:\b).(?U:\b)\B`, []string{"‿", "\u0301", "\u200c"}, []string{"a", "Ж", "?"}},
	{`(?U)\b.(?-U:\b).\b`, []string{"a\u200c", "_\u0301"}, []string{"Ж7", "е\u0301"}},
}

func TestPlaybackJavaBoundaries(t *testing.T)         { checkRunnerPatterns(t, false, boundaryPatterns) }
func TestRunnerExtensionsJavaBoundaries(t *testing.T) { checkRunnerPatterns(t, true, boundaryPatterns) }
