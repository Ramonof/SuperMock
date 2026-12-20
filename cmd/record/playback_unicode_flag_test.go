package main

import "testing"

var unicodePatterns = []patternCase{
	{`(?U)\w+\s\d+`, []string{"Жёлтый\u00a0３４", "茶 ٥", "a\u0301\u2003١"}, []string{"a +3", "a\u180e0", "abc"}},
	{`(?U:\d+)-\d+`, []string{"７-3"}, []string{"７-８", "a-3"}},
	{`(?U)(?-U:\w+)\W\w+`, []string{"tea:чай"}, []string{"чай:tea", "tea漢aa"}},
	{`(?U)[\w&&[^\d]]+`, []string{"π茶", "имя", "_\u200c"}, []string{"a٣", "Ā!"}},
	{`(?U)\p{Alpha}\p{XDigit}\p{Blank}\p{Punct}`, []string{"ΩＦ\u2003。", "Ж5\t!"}, []string{"ΩF\n!", "ΩF +"}},
	{`(?U)\S+\s\D+`, []string{"😀\u0085猫"}, []string{"a ٣"}},
}

func TestPlaybackJavaUnicodeMode(t *testing.T)         { checkRunnerPatterns(t, false, unicodePatterns) }
func TestRunnerExtensionsJavaUnicodeMode(t *testing.T) { checkRunnerPatterns(t, true, unicodePatterns) }
