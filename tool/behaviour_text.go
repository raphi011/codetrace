package main

import (
	"fmt"
	"slices"
	"strings"
)

// What one function did, as text for an agent and the terminal.

// telling is how much of it is printed.
type telling struct {
	ways, others int             // how many ways through the function, and other values for each
	full         bool            // values whole
	show         bool            // the commands that show a call
	told         map[string]bool // explanations that were printed for a function before this one, or nil for one alone
}

// once gives an explanation the first time.
func (k telling) once(s string) string {
	if k.told[s] {
		return ""
	}
	k.told[s] = true
	return s
}

func (b *Behaviour) print(k telling) {
	if k.told == nil {
		k.told = map[string]bool{}
	}
	fmt.Println(oneLine(fmt.Sprintf("%s (%s:%d-%d)", b.Name, b.File, b.Line, b.End)))
	if b.Of != "" {
		fmt.Printf("A function inside of %s. What it captured isn't among its arguments.\n", b.Of)
	}
	switch o := b.Now; {
	case b.One:
		fmt.Printf("Seen in this recording, not promised: %s.\n", o.often(true))
	case o != nil:
		fmt.Printf("Seen, not promised: %s.\n", o.often(false))
	default:
		fmt.Println("No recording has a call of it as it is now.")
	}
	known := b.State == reached && b.Reached == 0 && b.Now != nil && len(b.Now.Tests) > 0 && b.Now.Unnamed == 0 // only recordings tell, and those have been counted
	if !b.One && !known {
		s := map[string]string{reached: "by the code as it is now, " + count(b.Reached, "test reaches", "tests reach") + " it", atStart: "it only runs before or after the tests, not in one", unreached: "no test reaches it", unknown: "which tests reach it is unknown"}[b.State]
		if b.State == reached && b.Reached == 0 {
			s = "a recording has it, of a test that the index can't tell"
		}
		if b.Apart {
			s = b.Why
		} else if b.Why != "" {
			s += ": " + b.Why
		}
		fmt.Println(strings.ToUpper(s[:1]) + s[1:] + ".")
	}
	for _, n := range b.Notes {
		fmt.Println("Note:", n)
	}
	if b.Now != nil {
		b.Now.print(b, k)
	}

	title := "Never ran: no test runs these lines, and all tests are known"
	if b.One {
		title = "Didn't run in this recording"
	}
	places(title, b.Never)
	places("Unknown whether they ran", b.Unknown)
	unseen := []Place{}
	for i, l := range b.Code {
		if l.Is != reached {
			continue
		}
		if n := len(unseen) - 1; n >= 0 && !slices.ContainsFunc(b.Code[unseen[n].To-b.Line+1:i], func(l CodeLine) bool { return l.Is != noCode }) {
			unseen[n].To = l.N
		} else {
			unseen = append(unseen, Place{From: l.N, To: l.N, Text: strings.TrimSpace(l.Text)})
		}
	}
	if b.Now != nil {
		places("A test begins the code with these, but no recorded call ran them", unseen)
	}

	b.contact("Called by", b.Callers)
	b.contact("It called", b.Callees)
	for i, o := range b.Older {
		if i == 0 {
			fmt.Println("\nBefore a change. This says nothing about the function as it is now:")
		}
		fmt.Printf("\n== %s: %s.\n", strings.ToUpper(o.Why[:1])+o.Why[1:], o.often(false))
		if o.Source != nil {
			fmt.Println("Lines are as they were recorded.")
		}
		o.print(b, k)
	}
	if len(b.Missing) > 0 {
		s := ""
		if b.Now != nil && b.Now.Unnamed > 0 {
			s = " Some recordings are of a test that isn't known, which can be one of them."
		}
		old := len(slices.DeleteFunc(slices.Clone(b.Missing), func(m Missing) bool { return !m.Has }))
		if n := len(b.Missing) - old; old == 0 {
			fmt.Printf("\n%s the function and %s no recording.", count(n, "test reaches", "tests reach"), map[bool]string{true: "has", false: "have"}[n == 1])
		} else if fmt.Printf("\n%s the function without a recording of it as it is now: ", count(len(b.Missing), "test reaches", "tests reach")); n == 0 {
			fmt.Printf("%s one that doesn't count any more.", map[bool]string{true: "it has", false: "they have"}[old == 1])
		} else {
			fmt.Printf("%d without any, and %d with one that doesn't count any more.", n, old)
		}
		fmt.Printf("%s To record:\n", s)
		for i, m := range b.Missing {
			if i == max(10, k.ways) {
				fmt.Printf("  … %d more, -n shows them\n", len(b.Missing)-i)
				break
			}
			why := ""
			if m.Why != "" {
				why = " (" + m.Why + ")"
			}
			fmt.Printf("  %s%s\n    %s\n", m.Test, why, m.Do)
		}
	}
	if len(b.Maybe) > 0 {
		fmt.Println("\nNobody can tell whether these reach it:", listed(b.Maybe))
	}
	if !b.One && len(b.Recordings) > 0 {
		fmt.Println("\nRecordings:")
		for i, r := range b.Recordings {
			fmt.Printf("  R%d %s\n", i+1, r.says())
			if k.show {
				fmt.Printf("     %s\n", inShell(r.File))
			}
		}
		if s := k.once("R1#4 is call 4 in R1: codetrace show -t FILE 4"); k.show && s != "" {
			fmt.Println(s)
		}
	}
}

// says is what to know about a recording, in a line.
func (r Witness) says() string {
	s := []string{r.Date}
	if name := r.Test; name == "" {
		s = append([]string{r.Title}, append(s, "of a test that the index can't tell")...)
	} else {
		s = append([]string{name}, s...)
	}
	if r.Result == "failed" {
		s = append(s, "the test failed")
	}
	if r.Differs > 0 {
		s = append(s, fmt.Sprintf("it differs from the coverage in %s", count(r.Differs, "place", "places")))
	} else if !r.Checked {
		s = append(s, "not checked against a coverage")
	}
	return strings.Join(append(s, r.Age.Says...), ", ")
}

// often is how much was seen.
func (o *Observed) often(one bool) string {
	s := count(o.Calls, "call", "calls")
	if !one {
		s += " in " + count(o.Recordings, "recording", "recordings") + " of "
		switch {
		case o.Unnamed == 0:
			s += count(len(o.Tests), "test", "tests")
		case len(o.Tests) == 0:
			s += "tests that the index can't tell"
		default:
			s += fmt.Sprintf("%s and %d more that the index can't tell", count(len(o.Tests), "test", "tests"), o.Unnamed)
		}
	}
	if o.Counted > 0 {
		s += fmt.Sprintf(". %d more %s only counted, so nobody has seen what they did", o.Counted, map[bool]string{true: "was", false: "were"}[o.Counted == 1])
	}
	if o.More {
		s += ". There were others that weren't even counted"
	}
	return s
}

// ended is the end of a call in words.
func (b *Behaviour) ended(end string) string {
	return map[string]string{endReturned: "returned", endError: "returned an error", endPanicked: b.Panicked, endOpen: "hadn't ended when the recording did", endDropped: "was suspended and never went on"}[end]
}

// endOf is that of a way. A generator that nobody asks for more ends, too.
func (b *Behaviour) endOf(w *Way) string {
	if w.End == endReturned && w.Example.Yields != nil && len(w.Example.Gave) == 0 {
		return "ended"
	}
	return b.ended(w.End)
}

func (o *Observed) print(b *Behaviour, k telling) {
	if len(o.Ways) > 0 {
		fmt.Printf("\n%s.%s\n", count(len(o.Ways), "way through it was seen", "ways through it were seen"), k.once(" "+waySays+". "+shotSays+"."))
	}
	left := map[string]int{}
	for i, w := range o.Ways {
		if i >= k.ways {
			left[w.End]++
			continue
		}
		s := fmt.Sprintf("%d. It %s: %s", i+1, b.endOf(w), count(w.Calls, "call", "calls"))
		if !b.One && len(w.Tests) > 0 {
			s += " in " + listed(w.Tests)
		}
		fmt.Println("\n" + s)
		alike := map[string]int{} // values can differ in what isn't shown
		for _, x := range append([]*Shot{w.Example}, w.Others...) {
			alike[b.shot(x, true, k.full)]++
		}
		tell := func(x *Shot) string { return b.shot(x, alike[b.shot(x, true, k.full)] == 1, k.full) }
		fmt.Printf("   %s\n", tell(w.Example))
		if x := w.Example; x.Recv != nil && !dull(tidy(x.Recv.Value)) {
			fmt.Printf("     receiver %s = %s\n", x.Recv.Name, brief(tidy(x.Recv.Value), k.full))
		}
		for _, c := range w.Example.Changed {
			fmt.Printf("     at its end %s = %s\n", c.Name, brief(tidy(c.Value), k.full))
		}
		if w.Left > 0 && w.End != endPanicked {
			fmt.Printf("     left at line %d\n", w.Left)
		}
		if w.Twin {
			fmt.Println("     another way has the same lines. They differ in which parts of a line ran")
		}
		for _, x := range []struct {
			what string
			at   []Place
		}{{"ran, not in all other ways", w.Only}, {"didn't run", w.Skipped}, {"unknown whether it ran", w.Unsure}, {"of a function inside of it", w.Inner}} {
			if len(x.at) > 0 {
				fmt.Printf("     %s: %s\n", x.what, asLines(x.at))
			}
		}
		for j, x := range w.Others {
			if j == k.others {
				fmt.Printf("   … %d more with other values, -all shows them\n", len(w.Others)-j)
				break
			}
			fmt.Printf("   also %s\n", tell(x))
		}
	}
	if n := len(o.Ways) - k.ways; n > 0 {
		var s []string
		for _, e := range []string{endReturned, endError, endPanicked, endOpen, endDropped} {
			if left[e] > 0 {
				s = append(s, fmt.Sprintf("%d %s", left[e], b.ended(e)))
			}
		}
		fmt.Printf("\n… %s, -n shows them: %s\n", count(n, "more way", "more ways"), strings.Join(s, ", "))
	}
	if len(o.Errors) > 0 {
		fmt.Println("\nErrors that were seen:")
		for _, e := range o.Errors {
			v := brief(tidy(e.Text), k.full)
			if e.Text == "" {
				v = "(the recording doesn't tell what)"
			}
			fmt.Printf("  %s %s: %s, %s\n", b.ended(e.End), v, count(e.Calls, "call", "calls"), b.at(e.At))
		}
		if o.ErrorsMore > 0 {
			fmt.Printf("  … %d more\n", o.ErrorsMore)
		}
	}
	for i, x := range o.Odd {
		if i == 0 {
			fmt.Println("\nThe same arguments, another result. The recordings don't tell why:")
		}
		fmt.Printf("  given %s%s\n", asGiven(x.Given, true, k.full), x.says(b.One))
		alike := map[string]bool{}
		for _, s := range x.Shots {
			alike[b.shot(s, true, true)] = true
		}
		for _, s := range x.Shots {
			fmt.Printf("    %s\n", b.shot(s, len(alike) == len(x.Shots), k.full))
		}
		if x.More > 0 {
			fmt.Printf("    … %d more\n", x.More)
		}
	}
	if o.OddMore > 0 {
		fmt.Printf("  … %s with other results\n", count(o.OddMore, "more set of arguments", "more sets of arguments"))
	}
}

// says is what is known of what else was the same. It names no reason.
func (x Odd) says(one bool) string {
	var s []string
	if x.Loose != nil {
		s = append(s, strings.Join(x.Loose, ", ")+" only looks the same, as it wasn't recorded in full")
	}
	if x.Alike != nil {
		s = append(s, strings.Join(x.Alike, ", ")+" may only look the same: values of such a type, an interface or one with a pointer, can be written alike and differ")
	}
	switch x.Recv {
	case "same":
		s = append(s, "the receiver was recorded the same in some of them")
	case "other":
		s = append(s, "the receiver wasn't recorded the same")
	case "unknown":
		s = append(s, "whether the receiver was the same isn't known")
	}
	if x.Object != nil {
		in := fmt.Sprintf(" in R%d", x.Object.Recording+1)
		if one {
			in = ""
		}
		s = append(s, x.Object.Name+in+" was the receiver with each of these results")
	} else if x.Apart {
		s = append(s, "no two of these results are of the same object")
	}
	if x.Inside {
		s = append(s, "what it captured isn't recorded here")
	}
	if s == nil {
		return ""
	}
	return " (" + strings.Join(s, "; ") + ")"
}

func (b *Behaviour) at(a At) string {
	if b.One {
		return fmt.Sprintf("#%d", a.Call)
	}
	return fmt.Sprintf("R%d#%d", a.Recording+1, a.Call)
}

func brief(v string, full bool) string {
	if v = oneLine(v); full {
		return v
	}
	return cut(v, shown)
}

func asGiven(l []Named, clean, full bool) string {
	var a []string
	for _, x := range l {
		v := x.Value
		if clean {
			if v = tidy(v); dull(v) {
				continue
			}
		}
		a = append(a, x.Name+"="+brief(v, full))
	}
	if a == nil && len(l) == 0 {
		return "no arguments"
	}
	return strings.Join(a, ", ")
}

// shot is a call in a line. clean leaves out the types of values.
func (b *Behaviour) shot(s *Shot, clean, full bool) string {
	name := b.Name[strings.LastIndexByte(b.Name, '.')+1:]
	args := ""
	if len(s.Given) > 0 {
		args = asGiven(s.Given, clean, full)
	}
	val := func(v string) string {
		if clean {
			v = tidy(v)
		}
		return brief(v, full)
	}
	out := fmt.Sprintf("%s(%s)", name, args)
	for i, v := range s.Yields {
		if i == 0 {
			out += " gave on the way "
		} else if out += ", "; i == 5 && !full {
			out += fmt.Sprintf("… %d more", len(s.Yields)-i)
			break
		}
		out += val(v)
	}
	if len(s.Yields) > 0 && (s.End != endReturned || len(s.Gave) > 0) {
		out += ", then"
	}
	switch {
	case s.End == endPanicked:
		out += fmt.Sprintf(" %s at line %d", b.Panicked, s.Line)
		if s.Threw != "" {
			out += ": " + val(s.Threw)
		}
	case s.End == endOpen || s.End == endDropped:
		out += " " + b.ended(s.End)
	case len(s.Gave) > 0:
		var a []string
		for _, v := range s.Gave {
			a = append(a, val(v))
		}
		out += " -> " + strings.Join(a, ", ")
	}
	if s.Calls > 1 {
		return fmt.Sprintf("%s  [%d calls, first %s]", out, s.Calls, b.at(s.At))
	}
	return out + "  [" + b.at(s.At) + "]"
}

func asLines(l []Place) string {
	var a []string
	for _, p := range l {
		s := fmt.Sprint(p.From)
		if p.To > p.From {
			s += fmt.Sprint("-", p.To)
		}
		if p.Why != "" {
			s += " (" + p.Why + ")"
		}
		a = append(a, s)
	}
	return strings.Join(a, ", ")
}

func places(title string, l []Place) {
	if len(l) == 0 {
		return
	}
	fmt.Printf("\n%s:\n", title)
	for _, p := range l {
		s := fmt.Sprintf("line %d", p.From)
		if p.To > p.From {
			s = fmt.Sprintf("lines %d-%d", p.From, p.To)
		} else if p.Part {
			s = "a part of " + s
		}
		if p.Why != "" {
			s += ", " + p.Why
		}
		fmt.Printf("  %s: %s\n", s, cut(oneLine(p.Text), 100))
	}
}

func (b *Behaviour) contact(title string, l []Contact) {
	if len(l) == 0 {
		return
	}
	fmt.Printf("\n%s:\n", title)
	for i, c := range l {
		if i == 20 {
			fmt.Printf("  … %d more\n", len(l)-i)
			break
		}
		fmt.Printf("  %s\n", b.contactSays(c))
	}
}

func (b *Behaviour) contactSays(c Contact) string {
	s := c.Name
	if s == "" {
		s = "code that isn't recorded, such as the test or a library"
	}
	if c.Line > 0 {
		s += fmt.Sprintf(" at line %d", c.Line)
	}
	if c.Via != "" {
		s += ", through " + c.Via
	}
	if c.Go {
		s += ", which started it"
	}
	s += ": " + count(c.Calls, "call", "calls")
	if c.Counted > 0 {
		s += fmt.Sprintf(", %d of them only counted", c.Counted)
	}
	if c.At.Call >= 0 {
		s += ", such as " + b.at(c.At)
		if c.Calls == c.Counted {
			s = strings.Replace(s, ", such as ", ", in ", 1)
		}
	}
	if c.Old {
		s += ", before a change"
	}
	return s
}
