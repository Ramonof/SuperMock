package main

import "testing"

var escapePatterns = []patternCase{
	{`[\u0410-\u042F]+\u002E`, []string{"ЧАЙ.", "Я."}, []string{"404.", "ЧАЙx", "чай."}},
	{`\uD83D\uDE00{2}`, []string{"😀😀"}, []string{"😀", "😀😅"}},
	{`\u005c\u0068`, []string{`\h`}, []string{"\t", " "}},
	{`a\e\cAb`, []string{"a\x1b\x01b"}, []string{"aeb", "a\x01b"}},
	{`\Q\u0041\E\u0041`, []string{`\u0041A`}, []string{"AA"}},
}

func TestPlaybackJavaEscapes(t *testing.T)         { checkRunnerPatterns(t, false, escapePatterns) }
func TestRunnerExtensionsJavaEscapes(t *testing.T) { checkRunnerPatterns(t, true, escapePatterns) }
