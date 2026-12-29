package main

import (
	"embed"
	"fmt"
	"strings"
)

// The skill is all that an agent is told. It works from here and as an installed skill.
//
//go:embed skill
var skill embed.FS

func printGuide(args []string) {
	name := "SKILL"
	if len(args) > 0 {
		name = args[0]
	}
	b, err := skill.ReadFile("skill/" + name + ".md")
	if err != nil {
		var names []string
		fs, _ := skill.ReadDir("skill")
		for _, f := range fs {
			if n := strings.TrimSuffix(f.Name(), ".md"); n != "SKILL" {
				names = append(names, n)
			}
		}
		die("the guide has no part %q, only %s", name, strings.Join(names, ", "))
	}
	s := string(b)
	if strings.HasPrefix(s, "---\n") { // what only an installed skill needs
		if _, rest, ok := strings.Cut(s[4:], "\n---\n"); ok {
			s = strings.TrimLeft(rest, "\n")
		}
	}
	fmt.Print(s)
}
