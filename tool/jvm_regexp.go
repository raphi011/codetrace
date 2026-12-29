package main

import (
	"fmt"
	"regexp/syntax"
	"strings"
	"unicode"
)

// javaRegexp writes a regexp of Go's in Java's language, with the case ignored. Both have to
// agree on what is redacted, and what Go calls [[:alpha:]] or (?P<x>…) means something else
// there, or nothing. So this writes what Go understood, and only in forms that mean the same.
func javaRegexp(s string) (string, error) {
	re, err := syntax.Parse("(?i)"+s, syntax.Perl)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	javaNode(&b, re)
	return b.String(), nil
}

const asciiWord = "[0-9A-Za-z_]"

func javaNode(b *strings.Builder, re *syntax.Regexp) {
	all := func(sep string) {
		b.WriteString("(?:")
		for i, x := range re.Sub {
			if i > 0 {
				b.WriteString(sep)
			}
			javaNode(b, x)
		}
		b.WriteString(")")
	}
	class := func(r []rune) {
		b.WriteString("[")
		for i := 0; i < len(r); i += 2 {
			fmt.Fprintf(b, `\x{%x}-\x{%x}`, r[i], r[i+1])
		}
		b.WriteString("]")
	}
	switch re.Op {
	case syntax.OpNoMatch:
		b.WriteString("(?!)")
	case syntax.OpEmptyMatch:
		b.WriteString("(?:)")
	case syntax.OpLiteral:
		b.WriteString("(?:")
		for _, r := range re.Rune {
			same := []rune{r, r}
			for x := unicode.SimpleFold(r); re.Flags&syntax.FoldCase != 0 && x != r; x = unicode.SimpleFold(x) {
				same = append(same, x, x)
			}
			class(same)
		}
		b.WriteString(")")
	case syntax.OpCharClass:
		if len(re.Rune) == 0 {
			b.WriteString("(?!)")
			return
		}
		class(re.Rune)
	case syntax.OpAnyCharNotNL:
		b.WriteString(`[^\x{a}]`)
	case syntax.OpAnyChar:
		b.WriteString("(?s:.)")
	case syntax.OpBeginLine:
		b.WriteString(`(?<![^\x{a}])`)
	case syntax.OpEndLine:
		b.WriteString(`(?![^\x{a}])`)
	case syntax.OpBeginText:
		b.WriteString(`\A`)
	case syntax.OpEndText:
		b.WriteString(`\z`)
	case syntax.OpWordBoundary:
		b.WriteString("(?:(?<=" + asciiWord + ")(?!" + asciiWord + ")|(?<!" + asciiWord + ")(?=" + asciiWord + "))")
	case syntax.OpNoWordBoundary:
		b.WriteString("(?:(?<=" + asciiWord + ")(?=" + asciiWord + ")|(?<!" + asciiWord + ")(?!" + asciiWord + "))")
	case syntax.OpCapture, syntax.OpConcat:
		all("")
	case syntax.OpAlternate:
		all("|")
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		all("")
		switch re.Op {
		case syntax.OpStar:
			b.WriteString("*")
		case syntax.OpPlus:
			b.WriteString("+")
		case syntax.OpQuest:
			b.WriteString("?")
		case syntax.OpRepeat:
			fmt.Fprintf(b, "{%d,", re.Min)
			if re.Max >= 0 {
				fmt.Fprint(b, re.Max)
			}
			b.WriteString("}")
		}
		if re.Flags&syntax.NonGreedy != 0 {
			b.WriteString("?")
		}
	}
}
