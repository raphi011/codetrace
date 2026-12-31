package main

import (
	"flag"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// The history of an object: where the recording saw it, and which of its fields were different there. An adapter gives
// each object a number, which stands in the text of a value, as in Order#12{status: "new"}. Nobody sees it all the time,
// so a change is between two places, unless an event says which line made it.

// Objects is nil if the recording can't tell objects apart.
type Objects struct {
	List []Object `json:"list"`
	More int      `json:"more,omitempty"` // that were only seen inside others, and never seen to change
	Over int      `json:"over,omitempty"` // that aren't in the list only because it is full
	Full int      `json:"full,omitempty"` // so many had a number when the recorder gave no more. Nobody counts those that came later
}
type Object struct {
	ID      int      `json:"id"`
	Type    string   `json:"type"`
	Seen    int      `json:"seen"`            // how often
	Blind   []string `json:"blind,omitempty"` // fields that can't be compared, as they are cut or redacted
	More    int      `json:"more,omitempty"`  // entries of the kind inside that were left out
	Entries []Entry  `json:"entries"`
}

// ObjectAt is where an object was seen.
type ObjectAt struct {
	Q    int    `json:"q"`
	Call int    `json:"call"`
	How  string `json:"how"`            // in: when the call began, after: when it ended, out: as its result, at: on a line
	Line int    `json:"line,omitempty"` // for at
	Name string `json:"name,omitempty"` // the parameter, result or variable, and where in it: s.orders["a"]
}

// Entry is one thing in a history.
type Entry struct {
	ObjectAt
	Kind  string    `json:"kind"`            // first, passed, returned, inside (as a part of what was passed or returned), set (by the line) or changed (since From)
	Field string    `json:"field,omitempty"` // of set and changed
	Old   string    `json:"old,omitempty"`   // empty if it wasn't there, such as a key of a map
	New   string    `json:"new,omitempty"`   // for first, last and others without a field: all its fields. Objects in there are only named
	From  *ObjectAt `json:"from,omitempty"`  // where the old value was seen last
	Mixed bool      `json:"mixed,omitempty"` // two threads looked at the same time, so which value came first is unknown
	Blind bool      `json:"blind,omitempty"` // it was set, but the values are cut or redacted, so nobody can say whether they differ
}

const (
	maxInside  = 30    // entries of an object
	maxObjects = 20000 // of a recording
	maxState   = 2000  // characters
	maxPart    = 1000
)

// ---- reading values

// seenIn is what one value says of the objects in it.
type seenIn struct {
	text   string      // the value without numbers
	short  string      // the same, but objects are only named
	fields []fieldPart // of the value itself, if it is a struct that isn't an object
	objs   []found
}
type found struct {
	id     int
	typ    string
	path   string // where in the value it is. Empty: it is the value
	short  string
	fields []fieldPart
	cut    bool // some fields or keys aren't shown
	deep   int
}

// fieldPart is a field, or one in a struct that isn't an object of its own.
type fieldPart struct {
	path, text string
	leaf       bool
}

var tagged = regexp.MustCompile(`#(\d+)$`)

// objectsIn reads a value with numbers.
func objectsIn(v string) *seenIn {
	r := &reader{s: v}
	x := r.value("", 0)
	r.take(len(v) - r.i) // of what is no value that is known
	return &seenIn{string(r.b), x.short, x.fields, r.objs}
}

// reader goes through a value, and b gets what it reads, without the numbers.
type reader struct {
	s    string
	i    int
	b    []byte
	objs []found
}
type valueAt struct {
	short  string
	fields []fieldPart
}

func (r *reader) take(n int) string {
	x := r.s[r.i : r.i+n]
	r.b = append(r.b, x...)
	r.i += n
	return x
}
func (r *reader) at(s string) bool { return strings.HasPrefix(r.s[r.i:], s) }

// rest is how much there is until the next element, or the end of what this one is in.
func (r *reader) rest() int { return valueEnd(r.s[r.i:]) }

// name is how long the name of a type is that starts here, if a { follows it.
func (r *reader) name() (n int, ok bool) {
	for i, c := range r.s[r.i:] {
		switch {
		case c == '{':
			return i, true
		case c == ',' && r.s[r.i+i:] != "," && r.s[r.i+i+1] == ' ':
			return 0, false
		case !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune("&*_.$#<>,?", c):
			return 0, false
		}
	}
	return 0, false
}

func (r *reader) value(path string, deep int) valueAt {
	x, ok := valueAt{}, false
	if r.at("[") {
		x, ok = r.list(path, deep)
	} else if n, named := r.name(); named {
		x, ok = r.fields(n, path, deep)
	}
	more := r.take(r.rest()) // all of it, or such as ×5 after it
	if !ok {
		return valueAt{short: more}
	} else if more != "" {
		return valueAt{short: x.short + more}
	}
	return x
}

func (r *reader) list(path string, deep int) (valueAt, bool) {
	was, had := *r, len(r.objs)
	short := r.take(1)
	for k := 0; !r.at("]"); k++ {
		at := r.i
		short += r.value(path+"["+strconv.Itoa(k)+"]", deep+1).short
		if _, n := run(r.s[at:r.i]); n > 1 { // 7 ×5
			k += n - 1
		}
		if r.at(", ") {
			short += r.take(2)
		} else if !r.at("]") {
			*r = was
			r.objs = r.objs[:had]
			return valueAt{}, false
		}
	}
	return valueAt{short: short + r.take(1)}, true
}

// fields reads a struct or a map, whose name has n bytes. If it is none after all, nothing is read.
func (r *reader) fields(n int, path string, deep int) (valueAt, bool) {
	was, had := *r, len(r.objs)
	name := r.s[r.i : r.i+n]
	o := found{path: path, deep: deep}
	if m := tagged.FindStringSubmatchIndex(name); m != nil {
		o.id, _ = strconv.Atoi(name[m[2]:m[3]])
		name = name[:m[0]]
	}
	if o.typ = strings.TrimLeft(name, "&*"); o.id > 0 {
		r.objs = append(r.objs, o)
	}
	r.b = append(append(r.b, name...), '{')
	r.i += n + 1
	short := strings.Builder{}
	short.WriteString(o.typ + "{")
	for !r.at("}") {
		if r.at("…") {
			short.WriteString(r.take(r.rest()))
			o.cut = true
		} else if key := r.key(o.typ == "map"); key == "" {
			*r = was
			r.objs = r.objs[:had]
			return valueAt{}, false
		} else {
			short.WriteString(key + r.take(2))
			in := "." + key
			if o.typ == "map" {
				key = "[" + key + "]"
				in = key
			}
			x := r.value(path+in, deep+1)
			short.WriteString(x.short)
			o.fields = append(o.fields, fieldPart{key, x.short, x.fields == nil})
			for _, f := range x.fields {
				o.fields = append(o.fields, fieldPart{key + "." + f.path, f.text, f.leaf})
			}
		}
		if r.at(", ") {
			short.WriteString(r.take(2))
		} else if !r.at("}") {
			*r = was
			r.objs = r.objs[:had]
			return valueAt{}, false
		}
	}
	short.WriteString(r.take(1))
	if o.short = short.String(); o.id > 0 {
		r.objs[had] = o
		return valueAt{short: objectName(o.typ, o.id)}, true
	}
	if o.typ == "map" || o.cut {
		o.fields = nil
	}
	return valueAt{o.short, o.fields}, true
}

// key reads what is before a ": ", which it leaves. Objects in the key of a map are only read over.
func (r *reader) key(any bool) string {
	from, depth := len(r.b), 0
	for r.i < len(r.s) {
		switch c := r.s[r.i]; {
		case depth == 0 && r.at(": "):
			return string(r.b[from:])
		case !any && strings.IndexByte("{}[]()\", ", c) >= 0:
			return ""
		case c == '"':
			r.take(quoteEnd(r.s[r.i:]))
			continue
		case c == '{':
			if m := tagged.FindIndex(r.b[from:]); m != nil {
				r.b = r.b[:from+m[0]]
			}
			depth++
		case c == '[' || c == '(':
			depth++
		case c == '}' || c == ']' || c == ')':
			if depth--; depth < 0 {
				return ""
			}
		case depth == 0 && r.at(", "):
			return ""
		}
		r.take(1)
	}
	return ""
}

func objectName(typ string, id int) string {
	return typ[strings.LastIndexByte(typ, '.')+1:] + " #" + strconv.Itoa(id)
}

// ---- what events say

// sighting is a value of an event, with the objects in it.
type sighting struct {
	ObjectAt
	g, from int // the thread, and the event after which the values were read
	in      *seenIn
	slot    *string // the value as the trace has it, which may be redacted by now
	recv    bool    // it is what a method was called on
	set     string  // the object and its field that a line set to this
}

// setsFields checks what a v event says of the fields that its line set.
func setsFields(e event) error {
	if len(e.Set) > len(e.N) {
		return fmt.Errorf("%d in set for %d names", len(e.Set), len(e.N))
	}
	for _, s := range e.Set {
		if no, field, _ := strings.Cut(s, "."); s != "" {
			if n, err := strconv.Atoi(no); err != nil || n < 1 || field == "" {
				return fmt.Errorf("set: %q isn't an object's number and its field, such as 12.status", s)
			}
		}
	}
	return nil
}

// shift gives the objects of a later process other numbers than those before. most becomes the largest.
func (e *event) shift(by int, most *int) {
	no := func(s string) string {
		n, _ := strconv.Atoi(s)
		*most = max(*most, n+by)
		return strconv.Itoa(n + by)
	}
	for _, vs := range [][]string{e.In, e.Out} {
		for i, v := range vs {
			var b []byte
			from := 0
			for k := 0; k < len(v); k++ {
				if v[k] == '"' {
					k += quoteEnd(v[k:]) - 1
				} else if v[k] == '{' {
					if m := tagged.FindStringSubmatchIndex(v[from:k]); m != nil {
						b = append(append(b, v[from:from+m[2]]...), no(v[from+m[2]:from+m[3]])...)
						from = k
					}
				}
			}
			if b != nil {
				vs[i] = string(append(b, v[from:]...))
			}
		}
	}
	for i, s := range e.Set {
		if id, field, ok := strings.Cut(s, "."); ok {
			e.Set[i] = no(id) + "." + field
		}
	}
}

// saw keeps what the values of an event tell of objects. mask read them just before.
func (b *builder) saw(i int, e event, how string, names, vals []string) {
	fn := b.Fns[b.Nodes[i].Fn]
	for k, in := range b.marks {
		set := ""
		if how == "at" && k < len(e.Set) {
			set = e.Set[k]
		}
		if set != "" && in == nil {
			in = objectsIn(vals[k])
		}
		if in == nil || len(in.objs) == 0 && set == "" {
			continue
		}
		p := ObjectAt{Q: e.Q, How: how}
		if k < len(names) {
			p.Name = names[k]
		}
		if how == "out" && p.Name == "" {
			if p.Name = "return"; len(vals) > 1 {
				p.Name += "." + strconv.Itoa(k)
			}
		}
		if how == "at" {
			p.Line = e.ID
		}
		n := &b.Nodes[i]
		n.saw = append(n.saw, sighting{p, e.G, e.Q - 1 - e.Lag, in, &vals[k], fn.Recv && k == 0 && (how == "in" || how == "after"), set})
	}
}

// numbers takes the numbers of objects out of a value.
func (b *builder) numbers(v string) (string, *seenIn) {
	if !b.p.Objects || !strings.Contains(v, "#") {
		return v, nil
	}
	x := b.read[v]
	if x == nil {
		x = objectsIn(v)
		b.read[v] = x
	}
	return x.text, x
}

// ---- the history

// spot is a place with what it takes to say what came first.
type spot struct {
	ObjectAt
	g, from int
}

// beside tells whether two threads looked at the same time. s is the one that was logged later.
func (s spot) beside(o spot) bool { return s.g != o.g && s.from < o.Q }

type knownAs struct {
	text        string
	leaf        bool
	since, last spot // where this value was seen first, and last
	round       int  // of the track, when it was
}
type track struct {
	Object
	fields map[string]*knownAs
	alt    map[string][]*knownAs // values that were seen beside those
	blind  map[string]bool
	full   *spot  // when all keys of a map were seen
	was    *found // the last time that it was seen whole, where that was, and how often it was before
	at     spot
	round  int
	direct bool // it was passed, returned or held itself
	told   bool // an entry has all its fields
	inside int
}

// follow works out the history of all objects. The calls have their final numbers.
func (t *Trace) follow() {
	var all []sighting
	for i := range t.Nodes {
		for _, s := range t.Nodes[i].saw {
			s.Call = i
			all = append(all, s)
		}
		t.Nodes[i].saw = nil
	}
	slices.SortStableFunc(all, func(a, b sighting) int { return a.Q - b.Q })
	tracks, order := map[int]*track{}, []*track{}
	of := func(id int) *track {
		x := tracks[id]
		if x == nil {
			x = &track{Object: Object{ID: id}, fields: map[string]*knownAs{}, alt: map[string][]*knownAs{}, blind: map[string]bool{}}
			tracks[id], order = x, append(order, x)
		}
		return x
	}
	for a := 0; a < len(all); {
		b := a + 1
		for b < len(all) && all[b].Q == all[a].Q {
			b++
		}
		t.event(all[a:b], of)
		a = b
	}
	t.Objects = &Objects{List: []Object{}}
	for _, x := range order {
		if x.Type == "" { // a line set a field of it, and no value ever showed it
			x.Type = "unknown"
		} else if !x.direct && !slices.ContainsFunc(x.Entries, Entry.tells) {
			t.Objects.More++
			continue
		}
		if len(t.Objects.List) == maxObjects {
			t.Objects.Over++
			continue
		}
		if l := len(x.Entries); x.was != nil && x.at.Q > x.Entries[0].Q {
			e := Entry{ObjectAt: x.at.ObjectAt, Kind: "last", New: cut(x.was.short, maxState)}
			for l > 0 && x.Entries[l-1].Q > e.Q {
				l--
			}
			x.Entries = slices.Insert(x.Entries, l, e)
		}
		x.Blind = few(slices.Sorted(maps.Keys(x.blind)))
		t.Objects.List = append(t.Objects.List, x.Object)
	}
}

// event adds what one event tells. The same object can be in several of its values.
func (t *Trace) event(ss []sighting, of func(int) *track) {
	type best struct {
		*found
		s      sighting
		direct []ObjectAt // where it is the value itself, which can be in several
	}
	var ids []int
	seen := map[int]*best{}
	see := func(id int) *best {
		if seen[id] == nil {
			seen[id], ids = &best{}, append(ids, id)
		}
		return seen[id]
	}
	for i := range ss {
		s := &ss[i]
		hidden := *s.slot == redacted
		if s.set != "" {
			no, field, _ := strings.Cut(s.set, ".")
			id, _ := strconv.Atoi(no)
			x, parts := of(id), append([]fieldPart{{"", s.in.short, s.in.fields == nil}}, s.in.fields...)
			if hidden {
				parts = []fieldPart{{"", redacted, true}}
			}
			at := spot{s.ObjectAt, s.g, s.from}
			if x.Seen == 0 {
				x.Entries = append(x.Entries, Entry{ObjectAt: s.ObjectAt, Kind: "first"})
			}
			see(id)
			x.settle()
			for _, p := range parts {
				name := field
				if p.path != "" {
					name += "." + p.path
				}
				x.tell(at, fieldPart{name, p.text, p.leaf}, true)
			}
			x.was = nil
		}
		if hidden {
			continue
		}
		for k := range s.in.objs {
			o := &s.in.objs[k]
			b := see(o.id)
			if o.path == "" {
				b.direct = append(b.direct, s.ObjectAt)
			}
			if b.found == nil || o.deep < b.deep {
				b.found, b.s = o, *s
			}
		}
	}
	for _, id := range ids {
		x, b := of(id), seen[id]
		x.Seen++
		if b.found == nil {
			continue
		}
		p := b.s.ObjectAt
		p.Name += b.path
		if b.direct != nil {
			x.direct = true
		}
		first := len(x.Entries) == 0
		x.Type = b.typ
		x.look(spot{p, b.s.g, b.s.from}, b.found)
		add := func(p ObjectAt, kind string) {
			e := Entry{ObjectAt: p, Kind: kind}
			if first {
				e.Kind = "first"
			}
			if !x.told {
				e.New = cut(b.short, maxState)
			}
			first, x.told = false, true
			x.Entries = append(x.Entries, e)
		}
		for _, p := range b.direct {
			switch p.How {
			case "in":
				add(p, "passed")
			case "out":
				add(p, "returned")
			}
		}
		if first {
			add(p, "first")
		} else if b.direct == nil && (p.How == "out" || p.How == "in" && !b.s.recv) {
			if x.inside++; x.inside > maxInside {
				x.More++
				continue
			}
			add(p, "inside")
		}
	}
}

// settle notes for the fields when they were seen last, which look leaves out as long as nothing is new.
func (x *track) settle() {
	for _, k := range x.fields {
		if k.round == x.round && x.was != nil {
			k.last = x.at
		}
	}
}

// look compares all that a value shows of an object with what was known.
func (x *track) look(at spot, o *found) {
	if x.was != nil && (x.was == o || x.was.short == o.short) {
		x.at = at
		return
	}
	x.settle()
	x.round++
	there := map[string]bool{}
	for _, p := range o.fields {
		there[p.path] = true
		x.tell(at, p, false)
	}
	if o.typ == "map" && !o.cut {
		for _, name := range slices.Sorted(maps.Keys(x.fields)) {
			if k := x.fields[name]; k != nil && !there[name] && k.text != "" {
				if strings.Contains(name, "].") && !strings.HasSuffix(name, "]") { // a part of what is told anyway
					delete(x.fields, name)
					continue
				}
				x.tell(at, fieldPart{name, "", true}, false)
			}
		}
		x.full = &at
	}
	x.was, x.at = o, at
}

// tell takes the value of one field, and says if it isn't what it was.
func (x *track) tell(at spot, p fieldPart, set bool) {
	e := Entry{ObjectAt: at.ObjectAt, Kind: "changed", Field: p.path, New: cut(p.text, maxPart)}
	if set {
		e.Kind = "set"
	}
	now := &knownAs{p.text, p.leaf, at, at, x.round}
	if set {
		now.round = -1
	}
	k := x.fields[p.path]
	if k == nil {
		x.fields[p.path] = now
		if x.full != nil && p.path[0] == '[' && strings.HasSuffix(p.path, "]") {
			from := x.full.ObjectAt
			e.From, e.Mixed = &from, at.beside(*x.full)
			x.Entries = append(x.Entries, e)
		} else if set && p.leaf {
			e.Blind = !allThere(p.text)
			x.Entries = append(x.Entries, e)
		}
		return
	}
	how := "same"
	if k.leaf || p.leaf {
		how = compared(k.text, p.text)
	} else if kindOf(k.text) != kindOf(p.text) {
		how = "differs"
	}
	switch how {
	case "same":
		if k.last, k.round = at, now.round; !slices.ContainsFunc(x.alt[p.path], func(o *knownAs) bool { return at.beside(o.last) }) {
			delete(x.alt, p.path)
		}
		return
	case "unknown":
		x.blind[p.path] = true
		if set {
			from := k.last.ObjectAt
			e.Old, e.From, e.Blind = cut(k.text, maxPart), &from, true
			x.Entries = append(x.Entries, e)
		}
		if set || !allThere(k.text) {
			x.fields[p.path] = now
		}
		return
	}
	last, alt := k.last, x.alt[p.path]
	delete(x.alt, p.path)
	if at.beside(last) { // that one can have been read later than this one
		last = k.since
		x.alt[p.path] = append(alt, k)
	}
	e.Old, e.New = apartIn(k.text, p.text, maxPart)
	e.From = &last.ObjectAt
	e.Mixed = at.beside(k.since) || slices.ContainsFunc(alt, func(o *knownAs) bool { return compared(o.text, p.text) != "differs" })
	x.Entries = append(x.Entries, e)
	x.fields[p.path] = now
	if k.leaf != p.leaf || !p.leaf {
		for name := range x.fields {
			if strings.HasPrefix(name, p.path+".") {
				delete(x.fields, name)
			}
		}
	}
}

// kindOf is the type of a struct.
func kindOf(s string) string { n, _, _ := strings.Cut(s, "{"); return n }

// allThere tells whether all of a value is there. That of a function never is, and the text in a string says nothing.
func allThere(v string) bool {
	if v == "func" {
		return false
	}
	for i := 0; i < len(v); i++ {
		if v[i] == '"' {
			i += quoteEnd(v[i:]) - 1
		} else if strings.HasPrefix(v[i:], "…") || strings.HasPrefix(v[i:], "‹") {
			return false
		}
	}
	return true
}

// compared says whether two values are the same, or differ, or whether what is cut or redacted leaves that unknown.
func compared(a, b string) string {
	x, y := allThere(a), allThere(b)
	switch {
	case x && y && a == b:
		return "same"
	case a == b:
		return "unknown"
	case x && y:
		return "differs"
	case a == "" || b == "":
		return "differs"
	}
	if s, t := parts(untyped(a)), parts(untyped(b)); s != nil && t != nil {
		if kindOf(a) != kindOf(b) && (a[0] != '[' || b[0] != '[') {
			return "differs"
		}
		s, more, all := shownOf(s)
		t, more2, all2 := shownOf(t)
		if all && all2 && elements(s)+more != elements(t)+more2 {
			return "differs"
		}
		p, q := pairs(s), pairs(t)
		if a[0] == '[' {
			p, q = map[string]string{}, map[string]string{}
			for i := range min(len(s), len(t)) { // up to the first run
				_, n := run(s[i])
				_, m := run(t[i])
				if n > 1 || m > 1 {
					break
				}
				p[strconv.Itoa(i)], q[strconv.Itoa(i)] = s[i], t[i]
			}
		}
		for k, v := range p {
			if w, ok := q[k]; ok && compared(v, w) == "differs" {
				return "differs"
			}
		}
		return "unknown"
	}
	if a[0] == '"' && b[0] == '"' {
		s, t := strings.TrimSuffix(a[:quoteEnd(a)], `"`), strings.TrimSuffix(b[:quoteEnd(b)], `"`)
		if n := min(len(s), len(t)); s[:n] != t[:n] || x && len(s) < len(t) || y && len(t) < len(s) {
			return "differs"
		}
	}
	return "unknown"
}

// untyped is a value without the name of its type.
func untyped(v string) string {
	if n := kindOf(v); n != v && n != "map" && !strings.ContainsAny(n, "[\"(") {
		return v[len(n):]
	}
	return v
}

var moreThere = regexp.MustCompile(`^… (\d+) more$`)

// shownOf are the elements that are there, how many more there are, and whether that is known.
func shownOf(ps []string) (shown []string, more int, all bool) {
	all = true
	for _, p := range ps {
		if m := moreThere.FindStringSubmatch(p); m != nil {
			more, _ = strconv.Atoi(m[1])
		} else if strings.HasPrefix(p, "…") {
			all = false
		} else {
			shown = append(shown, p)
		}
	}
	return
}

// apartIn shortens two values that differ, so that it still shows.
func apartIn(a, b string, most int) (string, string) {
	x, y := cut(a, most), cut(b, most)
	if x != y || a == b {
		return x, y
	}
	n := 0
	for n < min(len(a), len(b)) && a[n] == b[n] {
		n++
	}
	for n = max(0, n-20); n > 0 && (a[n]&0xc0 == 0x80); n-- { // not within a character
	}
	return cut("…"+a[n:], most), cut("…"+b[n:], most)
}

// ---- files, the terminal and agents

// checkObjects makes sure that a history is of calls and lines that are there. n has the lines of the files.
func (t *Trace) checkObjects(n map[string]int) error {
	if t.Objects == nil {
		return nil
	}
	if t.Objects.Full < 0 {
		return fmt.Errorf("objects.full is %d", t.Objects.Full)
	}
	seen := map[int]bool{}
	for i, o := range t.Objects.List {
		if o.ID < 1 || seen[o.ID] || len(o.Entries) == 0 {
			return fmt.Errorf("objects.list[%d]: %d is no number of its own, or it has no entries", i, o.ID)
		}
		seen[o.ID] = true
		for k, e := range o.Entries {
			for _, p := range []*ObjectAt{&e.ObjectAt, e.From} {
				if p != nil && (p.Call < 0 || p.Call >= len(t.Nodes) || p.Line < 0 || p.Line > n[t.Fns[t.Nodes[p.Call].Fn].File]) {
					return fmt.Errorf("objects.list[%d].entries[%d]: there is no line %d in nodes[%d]", i, k, p.Line, p.Call)
				}
			}
			if !slices.Contains([]string{"first", "passed", "returned", "inside", "set", "changed", "last"}, e.Kind) || !slices.Contains([]string{"in", "after", "out", "at"}, e.How) ||
				e.Kind == "changed" && e.From == nil || e.From != nil && !slices.Contains([]string{"in", "after", "out", "at"}, e.From.How) {
				return fmt.Errorf("objects.list[%d].entries[%d]: %q at %q isn't known", i, k, e.Kind, e.How)
			}
		}
	}
	return nil
}

func (o *Objects) calm() {
	if o == nil {
		return
	}
	for i := range o.List {
		x := &o.List[i]
		x.Type = oneLine(x.Type)
		calmList(oneLine, x.Blind)
		for k := range x.Entries {
			e := &x.Entries[k]
			calmAll(oneLine, &e.Name, &e.Field)
			calmAll(calm, &e.Old, &e.New)
			if e.From != nil {
				e.From.Name = oneLine(e.From.Name)
			}
		}
	}
}

func (o *Objects) find(id int) *Object {
	for i := range o.List {
		if o.List[i].ID == id {
			return &o.List[i]
		}
	}
	return nil
}

func (o *Object) name() string { return objectName(o.Type, o.ID) }

// changes is how many of its fields' changes were seen.
func (o *Object) changes() (n int) {
	for _, e := range o.Entries {
		if e.Kind == "changed" || e.Kind == "set" && !e.Blind && e.From != nil {
			n++
		}
	}
	return
}

// tells is whether an entry is about a field.
func (e Entry) tells() bool { return e.Kind == "set" || e.Kind == "changed" }

// where says where a place is.
func (t *Trace) where(p ObjectAt) string {
	call := fmt.Sprintf("#%d %s", p.Call, t.name(p.Call))
	switch p.How {
	case "in":
		return "when " + call + " began, as " + p.Name
	case "after":
		return "when " + call + " ended, as " + p.Name
	case "out":
		return "when " + call + " returned it, as " + p.Name
	}
	return fmt.Sprintf("at line %d of %s, as %s", p.Line, call, p.Name)
}

// objectOf names the object that a call was given or returned under a name, for the end of a line.
func (t *Trace) objectOf(call int, how, name string) string {
	if t.Objects == nil {
		return ""
	}
	for i := range t.Objects.List {
		o := &t.Objects.List[i]
		if slices.ContainsFunc(o.Entries, func(e Entry) bool {
			return e.Call == call && e.How == how && e.Name == name && (e.Kind == "first" || e.Kind == "passed" || e.Kind == "returned")
		}) {
			return "    // " + o.name()
		}
	}
	return ""
}

const noObjects = "This recording doesn't tell objects apart, so nobody can follow one through it. Its language can't do it, or it was made by an older codetrace: then record it again."

func history(args []string) {
	kind, all := "", false
	t, _, ids := open("history", args, func(f *flag.FlagSet) {
		f.StringVar(&kind, "type", "", "only list objects of this type, such as Order")
		f.BoolVar(&all, "all", false, "in the list: also objects without a change. In a history: also where it was only a part of what was passed")
	})
	if t.Objects == nil {
		die("%s", noObjects)
	}
	if len(ids) == 0 {
		t.listObjects(kind, all)
		return
	}
	for x, a := range ids {
		i, err := strconv.Atoi(strings.TrimPrefix(a, "#"))
		o := t.Objects.find(i)
		if err != nil || o == nil {
			if err == nil && t.Objects.More+t.Objects.Over+t.Objects.Full > 0 {
				die("there is no history of an object %s. codetrace history -all lists those that have one, and says which were left out", a)
			}
			die("no object %s. codetrace history -all lists them", a)
		}
		if x > 0 {
			fmt.Println()
		}
		t.printHistory(o, all)
	}
}

func (t *Trace) listObjects(kind string, all bool) {
	shown, still := 0, 0
	for i := range t.Objects.List {
		o := &t.Objects.List[i]
		if kind != "" && o.Type != kind && !strings.HasSuffix(o.Type, "."+kind) {
			continue
		}
		n := o.changes()
		if !all && !slices.ContainsFunc(o.Entries, Entry.tells) {
			still++
			continue
		}
		shown++
		first := ""
		for _, e := range o.Entries {
			if e.New != "" && e.Field == "" {
				first = "  " + cut(oneLine(tidy(e.New)), 80)
				break
			}
		}
		less := ""
		if o.More > 0 {
			less = fmt.Sprintf(" (%s where it was a part of something else left out)", count(o.More, "place", "places"))
		}
		fmt.Printf("%s  %s, seen %s%s, first %s%s\n", o.name(), count(n, "change", "changes"), count(o.Seen, "time", "times"), less, t.where(o.Entries[0].ObjectAt), first)
	}
	if shown == 0 {
		fmt.Println("No such object was seen to change.")
	}
	if still > 0 {
		fmt.Printf("%s without a change that was seen. List them with history -all.\n", count(still, "object", "objects"))
	}
	if n := t.Objects.More; n > 0 {
		fmt.Printf("%s only seen inside others and never seen to change, so there is no history.\n", count(n, "more was", "more were"))
	}
	if n := t.Objects.Over; n > 0 {
		fmt.Printf("%s left out, whatever their type, because a recording keeps the histories of %d objects. Nothing here tells whether they changed.\n", count(n, "more object was", "more objects were"), maxObjects)
	}
	if n := t.Objects.Full; n > 0 {
		fmt.Printf("The recorder stopped numbering objects after %d. Those that came later have no history, and nothing counts them: one that isn't listed can have been there, and changed.\n", n)
	}
}

// printHistory says what is known of an object, and only that.
func (t *Trace) printHistory(o *Object, all bool) {
	fmt.Printf("%s: seen %s, %s\n", o.name(), count(o.Seen, "time", "times"), count(o.changes(), "change", "changes"))
	fmt.Println("It is only seen where a call begins or ends and where a line sets a variable. A change says which line made it, or between which places nobody knows what did.")
	inside := 0
	there := func(s string) string {
		if s == "" {
			return "(not there)"
		}
		return s
	}
	for _, e := range o.Entries {
		was, is := tidy(e.Old), tidy(e.New)
		if was == is { // they differ in what tidy leaves out, such as their types
			was, is = e.Old, e.New
		}
		was, is = apartIn(oneLine(was), oneLine(is), shown)
		was, is = there(was), there(is)
		at := t.where(e.ObjectAt)
		switch e.Kind {
		case "inside":
			if inside++; !all {
				continue
			}
			fmt.Printf("  inside    %s\n", at)
		case "set":
			line := fmt.Sprintf("line %d of #%d %s", e.Line, e.Call, t.name(e.Call))
			switch {
			case e.Blind:
				fmt.Printf("  set       %s: by %s, to %s. It is cut or redacted, so whether it changed is unknown\n", e.Field, line, is)
			case e.From == nil:
				fmt.Printf("  set       %s: %s, by %s. What it was before wasn't seen\n", e.Field, is, line)
			default:
				fmt.Printf("  set       %s: %s -> %s, by %s\n", e.Field, was, is, line)
				if e.From.Call != e.Call {
					fmt.Printf("            it was %s last %s\n", was, t.where(*e.From))
				}
			}
		case "changed":
			fmt.Printf("  changed   %s: %s -> %s, by unknown code\n", e.Field, was, is)
			fmt.Printf("            between %s\n", t.where(*e.From))
			fmt.Printf("            and %s\n", at)
		default:
			fmt.Printf("  %-9s %s\n", e.Kind, at)
			if e.New != "" {
				fmt.Printf("            %s\n", cut(oneLine(tidy(e.New)), 2*shown))
			}
		}
		if e.Mixed {
			fmt.Printf("            another %s saw it at the same time, so which value came first is unknown\n", t.Lang.Task)
		}
	}
	if o.Blind != nil {
		fmt.Printf("Cut, redacted or a function, so changes can be missing: %s\n", strings.Join(o.Blind, ", "))
	}
	if inside > 0 && !all {
		fmt.Printf("It was passed %s as a part of something else: history -all %d\n", count(inside+o.More, "time", "times"), o.ID)
	}
	if o.More > 0 {
		fmt.Printf("Left out: %s where it was only a part of something else, because a history keeps %d of them. Its changes are all here.\n", count(o.More, "more place", "more places"), maxInside)
	}
}
