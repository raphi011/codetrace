package main

import (
	"fmt"
	"slices"
	"strings"
)

// The page has the steps between recorded values worked out, so it needs no rules of its own. Texts are numbers in the
// page's values.
type pageOrigin struct {
	Why   string         `json:"why,omitempty"` // why there is nothing to show
	Steps []pageStep     `json:"steps"`
	Of    map[string]int `json:"of"`            // the step of a value, by call and place: 7.i0 is its first argument, 7.o0 its first result, 7.v3.1 the second name of the fourth of vals. A path into the value can follow
	Cut   bool           `json:"cut,omitempty"` // there was no room for all
}
type pageStep struct {
	Kind  string `json:"k"`
	Call  int    `json:"c"`
	File  string `json:"file,omitempty"` // if there is no call
	Line  int    `json:"l,omitempty"`
	Q     int    `json:"q,omitempty"` // an event of the round that it was in
	Name  int    `json:"n"`
	Value int    `json:"v"`
	Round int    `json:"r,omitempty"` // of the loop around it, in the current round of the one around that
	How   int    `json:"h"`
	Why   int    `json:"w"`
	Whole bool   `json:"d,omitempty"`
	From  []int  `json:"s,omitempty"`
	Maybe []int  `json:"m,omitempty"`
}

const (
	originRoom  = 60_000    // steps in a page
	originWait  = 5_000_000 // and how much work for them
	originParts = 24        // of a value that a reader can ask for in the page
)

func (t *Trace) pageOrigin(p *pool) (out *pageOrigin) {
	if err := tried(func() { out = t.wayBack(p) }); err != nil {
		return &pageOrigin{Steps: []pageStep{}, Of: map[string]int{}, Why: originFailed}
	}
	return
}

func (t *Trace) wayBack(p *pool) *pageOrigin {
	out := &pageOrigin{Steps: []pageStep{}, Of: map[string]int{}}
	if t.Flow == nil {
		out.Why = t.noFlow()
		return out
	}
	o := t.origins()
	o.most = originWait
	each := func(f func(key string, s valueSpot, v string) bool) {
		for i, n := range t.Nodes {
			for j, v := range n.In {
				if !f(fmt.Sprintf("%d.i%d", i, j), valueSpot{'i', i, j, 0, ""}, v) {
					return
				}
			}
			for j, v := range n.Out {
				if !f(fmt.Sprintf("%d.o%d", i, j), valueSpot{'o', i, j, 0, ""}, v) {
					return
				}
			}
			for j, x := range n.Vals {
				for k, v := range x.V {
					if !f(fmt.Sprintf("%d.v%d.%d", i, j, k), valueSpot{'v', i, j, k, ""}, v) {
						return
					}
				}
			}
		}
	}
	ask := func(key string, s valueSpot) bool {
		if len(o.steps) >= originRoom || o.work >= originWait {
			out.Cut = true
			return false
		}
		n := len(o.steps)
		if i := o.ask(s); o.work < originWait {
			out.Of[key] = i
			return true
		}
		o.steps, out.Cut = o.steps[:n], true // it isn't the whole answer
		return false
	}
	each(func(key string, s valueSpot, _ string) bool { return ask(key, s) })
	each(func(key string, s valueSpot, v string) bool {
		for _, path := range leaves(tidy(v), "", originParts) {
			if s.path = path; !ask(key+path, s) {
				return false
			}
		}
		return true
	})
	num := func(s string) int { return p.numbers([]string{s})[0] }
	for _, x := range o.steps {
		s := pageStep{Kind: x.Kind, Call: x.Call, Line: x.Line, Name: num(x.Name), Value: num(x.Value), Q: x.q, How: num(x.How), Why: num(x.Why), Whole: x.Whole, From: x.From, Maybe: x.Maybe}
		if x.Call < 0 {
			s.File = x.File
		}
		if x.Round > 0 {
			s.Round = o.roundHere(x.Call, x.Line, x.q)
		}
		out.Steps = append(out.Steps, s)
	}
	return out
}

// leaves are the paths to the parts of a value, at most so many.
func leaves(v, path string, most int) (out []string) {
	ps := parts(v)
	at := 0
	for _, p := range ps {
		if len(out) >= most {
			break
		}
		if strings.HasPrefix(p, "…") {
			continue
		}
		k, x, named := pair(p)
		switch {
		case strings.HasPrefix(v, "["):
			if x, n := run(p); n == 1 {
				k = fmt.Sprintf("%s[%d]", path, at)
				at++
				out = append(append(out, k), leaves(x, k, most-len(out)-1)...)
			} else {
				at += n
			}
			continue
		case !named:
			continue
		case strings.HasPrefix(v, "map"):
			k = path + "[" + k + "]"
		default:
			k = path + "." + k
		}
		if _, ok := field(v, strings.TrimPrefix(k, path)); ok {
			out = append(append(out, k), leaves(x, k, most-len(out)-1)...)
		}
	}
	return slices.Clip(out[:min(len(out), most)])
}
