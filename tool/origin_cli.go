package main

import (
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// spots finds the recorded values of a call that a name means, in their order. A path into the value may follow the name.
func (t *Trace) spots(i int, name string, line int) (out []valueSpot) {
	n := t.Nodes[i]
	f := t.Fns[n.Fn]
	best := -1
	see := func(s valueSpot, known, v string) {
		rest, ok := strings.CutPrefix(name, known)
		if !ok || known == "" || rest != "" && rest[0] != '.' && rest[0] != '[' {
			return
		}
		if _, ok := field(tidy(v), rest); !ok {
			return
		}
		if len(known) > best {
			best, out = len(known), nil
		}
		if s.path = rest; len(known) == best {
			out = append(out, s)
		}
	}
	for j, v := range n.In {
		if j < len(f.Params) && (line == 0 || line == f.Line) {
			see(valueSpot{'i', i, j, 0, ""}, f.Params[j], v)
		}
	}
	for j, v := range n.Vals {
		if line == 0 || line == v.Line {
			for k, x := range v.N {
				see(valueSpot{'v', i, j, k, ""}, x, v.V[k])
			}
		}
	}
	if line == 0 && out == nil {
		for j, v := range n.Out {
			if j < len(f.Results) {
				see(valueSpot{'o', i, j, 0, ""}, fmt.Sprintf("return.%d", j), v)
				if len(n.Out) == 1 {
					see(valueSpot{'o', i, j, 0, ""}, "return", v)
				}
			}
		}
	}
	return
}

// noFlow says why nothing tells where values of a trace come from.
func (t *Trace) noFlow() string {
	for _, a := range adapters {
		if l, err := a.language(); err == nil && l.ID == t.Lang.ID && l.flows {
			return "This recording is from an older codetrace, which didn't note where values come from. Record it again."
		}
	}
	return "Where a value came from isn't available for " + t.Lang.Name + " yet."
}

const originSteps = 60 // of an answer in the terminal, unless all are asked for

func originCommand(args []string) {
	line, round, all := 0, 0, false
	t, _, rest := open("origin", args, func(f *flag.FlagSet) {
		about := f.Usage
		f.Usage = func() {
			about()
			fmt.Fprintln(f.Output(), "\n"+originTrial)
		}
		f.IntVar(&line, "line", 0, "the value that the name got on this line")
		f.IntVar(&round, "round", 0, "in this round of the loop around the line")
		f.BoolVar(&all, "all", false, "all steps, however many")
	})
	if len(rest) != 2 {
		die("which value? codetrace origin ID NAME, with an ID from codetrace outline and a name from codetrace show, such as total, order.Total or return")
	}
	i, err := strconv.Atoi(strings.TrimPrefix(rest[0], "#"))
	if err != nil || i < 0 || i >= len(t.Nodes) {
		die("no call %s, IDs go from 0 to %d", rest[0], len(t.Nodes)-1)
	}
	if t.Flow == nil {
		die("%s", t.noFlow())
	}
	s := t.spots(i, rest[1], line)
	if round > 0 {
		s = slices.DeleteFunc(s, func(s valueSpot) bool {
			return s.kind != 'v' || t.roundOf(i, t.Nodes[i].Vals[s.a].Line, t.Nodes[i].Vals[s.a].Q) != round
		})
	}
	if len(s) == 0 {
		die("call %d has no recorded value named %s there. codetrace show %d lists them", i, rest[1], i)
	}
	if n := len(s); n > 1 {
		fmt.Printf("%s had %d values in call %d. This is about the last one: -line and -round pick another.\n", rest[1], n, i)
	}
	must(t.answer(s[len(s)-1], all))
}

func (t *Trace) answer(s valueSpot, all bool) error {
	if err := tried(func() {
		o := t.origins()
		root := o.ask(s)
		o.print(root, all)
	}); err != nil {
		return fmt.Errorf("%s (%v)", originFailed, err)
	}
	fmt.Println(originTrial)
	return nil
}

const (
	originTrial  = "Experimental: worked out from the recording and the source, it can still be wrong. Check the lines it names."
	originFailed = "codetrace failed to work out where the values of this recording came from. That is a fault of codetrace: all else in the recording is as it was."
)

// tried does something with origins. If it goes wrong, only they are lost.
func tried(do func()) (err error) {
	defer func() {
		if x := recover(); x != nil {
			err = fmt.Errorf("%v", x)
		}
	}()
	do()
	return
}

// print writes the way back as a tree. What was told already isn't told twice.
func (o *origins) print(root int, all bool) {
	at, n, left := map[int]int{}, 0, 0
	var walk func(i, d int, mark string)
	walk = func(i, d int, mark string) {
		x := o.steps[i]
		pad := strings.Repeat("  ", min(d, 30))
		if k, ok := at[i]; ok {
			fmt.Printf("%s%s%s, see (%d)\n", pad, mark, oneLine(x.Name), k)
			return
		}
		if !all && n >= originSteps {
			left++
			return
		}
		if x.Kind == "in" || x.Kind == "out" || x.Kind == "var" {
			n++
			at[i] = n
		}
		fmt.Printf("%s%s%s\n", pad, mark, o.sentence(x, n))
		pad += "    "
		if x.How != "" && x.How != x.Name {
			fmt.Printf("%sby %s\n", pad, oneLine(x.How))
		}
		if d == 0 && x.Whole {
			fmt.Printf("%snote: this is about the whole. What is in it can have been changed since: ask for a part, such as %s.Name or %s[0].\n", pad, oneLine(x.Name), oneLine(x.Name))
		} else if x.Whole {
			fmt.Printf("%snote: this is about the whole. What is in it can have been changed since.\n", pad)
		}
		if x.Why != "" && (x.Kind == "in" || x.Kind == "out" || x.Kind == "var") {
			fmt.Printf("%snote: %s.\n", pad, oneLine(x.Why))
		}
		for _, k := range x.From {
			walk(k, d+1, "<- ")
		}
		for _, k := range x.Maybe {
			m := o.steps[k]
			fmt.Printf("%ssame value, not proven: %s\n", pad, o.sentence(m, 0))
		}
	}
	walk(root, 0, "")
	if left > 0 {
		fmt.Printf("%s left out: -all shows all of it\n", count(left, "branch", "branches"))
	}
}

// ends are where the ways back from a step end, each once: a literal as it is in the source, and the kind of any other.
func (o *origins) ends(root int) (out []string) {
	seen := map[int]bool{}
	var walk func(i int)
	walk = func(i int) {
		x := o.steps[i]
		if seen[i] {
			return
		}
		seen[i] = true
		for _, k := range x.From {
			walk(k)
		}
		if x.From != nil {
			return
		}
		s := x.Kind
		if s == "source" && x.Value != "" {
			s = x.Value
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	walk(root)
	return
}

func (o *origins) sentence(x Origin, n int) string {
	where := ""
	if x.File != "" {
		where = fmt.Sprintf("%s:%d", x.File, x.Line)
		if x.Call >= 0 {
			where = fmt.Sprintf("#%d %s, %s", x.Call, o.name(x.Call), where)
		}
	}
	v := x.Name
	if x.Value != "" {
		if v != "" {
			v += " = "
		}
		v += cut(x.Value, shown)
	}
	switch x.Kind {
	case "in", "out", "var":
		what := map[string]string{"in": "given to ", "out": "returned by "}[x.Kind]
		if x.Round > 0 {
			where += fmt.Sprintf(", round %d", x.Round)
		}
		s := fmt.Sprintf("%s  [%s%s]", v, what, where)
		if n > 0 {
			s = fmt.Sprintf("(%d) %s", n, s)
		}
		return oneLine(s)
	case "source":
		if v == "" {
			v = x.Why
		} else {
			v += ", in the source"
		}
	case "zero", "made":
		v = strings.TrimPrefix(v+": "+x.Why, ": ")
	case "outside":
		v = "from outside: " + strings.TrimPrefix(v+": "+x.Why, ": ")
	default:
		v = "unknown: " + strings.TrimPrefix(v+": "+x.Why, ": ")
	}
	return oneLine(fmt.Sprintf("%s  [%s]", v, where))
}
