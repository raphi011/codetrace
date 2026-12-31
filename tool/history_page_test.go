package main

import (
	"fmt"
	"strings"
	"testing"
)

// The page tells the same, and each entry leads to its line, in the round where it ran.
func TestHistoryPage(t *testing.T) {
	if apart(t) {
		return
	}
	tr := recorded(t, "-dir", "testdata/objects", "-run", "^TestRounds$")
	said := page(t, tr, "objects")
	total := 0
	for i := range 3 {
		for j := range 2 {
			was := total
			total += 10*i + j + 1
			has(t, said, fmt.Sprintf("Set by line %d of objects.rounds, as o.Total | code o.Total = %d\n    Total: set to %d, last seen as %d at", shopLine(t, "o.Total += 10*i"), total, total, was))
		}
	}
	has(t, said, "== Order #1\nFirst seen at line", "Passed to objects.check, as o | head", "objects.check has o:Order #1", "\n1.i0 is Order #1\n")
	if strings.Contains(said, "an address of another") {
		t.Errorf("a number alone doesn't say which object it is:\n%s", said)
	}
	if strings.Contains(said, "nowhere") {
		t.Errorf("an entry leads nowhere:\n%s", said)
	}

	x := recorded(t, "-dir", "testdata/objects", "-skip", "ledger", "-run", "^TestHidden$")
	has(t, page(t, x, "objects"), "Changed by unknown code between the end of objects.book (call 1) and the start of objects.book (call 2), as e | head", `    State: "open" -> "closed"`)

	tr.Objects.More, tr.Objects.Over, tr.Objects.List[0].More = 1, 3, 2
	tr.Objects.List[0].Left, tr.Objects.List[0].Blind = 7, []string{"Token"}
	has(t, page(t, tr, "objects"), "1 more was only seen inside others and never seen to change", "3 more objects were left out, because a recording keeps", "Nothing here tells whether they changed.",
		"2 places where it was only a part of something else were left out. No change is left out for that. 7 more changes were left out, because", "Order #1: Changes can be missing: Token")

	tr.Objects = nil
	if said := page(t, tr, "objects"); said != "none\n" {
		t.Errorf("an old recording has a history: %s", said)
	}
}
