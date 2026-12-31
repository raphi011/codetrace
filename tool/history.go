package main

import (
	"flag"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The history of an object: where the recording saw it, and which of its fields were different there. An adapter gives
// each object a number, which stands in the text of a value, as in Order#12{status: "new"}. Nobody sees it all the time,
// so a change is between two places, unless an event says which line made it.

// Objects is nil if the recording can't tell objects apart.
type Objects struct {
	List []Object `json:"list"`
	More int      `json:"more,omitempty"` // that were only seen inside others, and never seen to change
	Dim  int      `json:"dim,omitempty"`  // of More: in these changes can be missing, as they have fields that can't be compared
	Over int      `json:"over,omitempty"` // that aren't in the list only because it is full
	Full int      `json:"full,omitempty"` // so many had a number when the recorder gave no more. Nobody counts those that came later
}
type Object struct {
	ID      int      `json:"id"`
	Type    string   `json:"type"`
	Seen    int      `json:"seen"`            // how often
	Blind   []string `json:"blind,omitempty"` // fields that can't be compared, as they are cut, redacted or look like others
	More    int      `json:"more,omitempty"`  // entries of the kind inside that were left out
	Left    int      `json:"left,omitempty"`  // changes that were left out, as there are too many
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
	Blind bool      `json:"blind,omitempty"` // it was set, but the values are cut, redacted or look like others, so nobody can say whether they differ
}

const (
	maxInside  = 30    // entries of an object
	maxChanges = 1000  // of an object
	maxObjects = 20000 // of a recording
	maxState   = 2000  // characters
	maxPart    = 1000

	// what the names of fields that can't be compared say of those that weren't shown
	moreFields = "fields that weren't shown"
	moreKeys   = "keys that weren't shown"
)

// ---- reading values

// seenIn is what one value says of the objects in it.
type seenIn struct {
	text   string      // the value without numbers
	short  string      // the same, but objects are only named
	fields []fieldPart // of the value itself, if it is a struct that isn't an object
	vague  []string    // see found
	objs   []found
}
type found struct {
	id     int
	typ    string
	path   string // where in the value it is. Empty: it is the value
	short  string
	fields []fieldPart
	vague  []string // fields that nobody can tell from others, such as two with the same name. They aren't in fields
	cut    bool     // some fields or keys aren't shown
	deep   int
}

// fieldPart is a field, or one in a struct that isn't an object of its own.
type fieldPart struct {
	path, up, text string // up is the path of the struct that it is in, empty for the object
	leaf           bool
}

// tagged is the number at the end of a type's name. Equal neighbours in a list are written once, with the numbers of all.
var tagged = regexp.MustCompile(`#(\d+(?:/\d+)*)$`)

var inner = regexp.MustCompile(`^#(\d+)\{`)

// tags finds the numbers in a value: where each # is, and the { after it. The text in strings is the user's.
func tags(v string) (at [][2]int) {
	for i := 0; i < len(v); i++ {
		if v[i] == '"' {
			i += quoteEnd(v[i:]) - 1
		} else if v[i] == '#' {
			k := i + 1
			for k < len(v) && (v[k] >= '0' && v[k] <= '9' || v[k] == '/') {
				k++
			}
			if k < len(v) && v[k] == '{' && tagged.MatchString(v[i:k]) {
				at = append(at, [2]int{i, k})
				i = k
			}
		}
	}
	return
}

// retag gives the numbers in a value another text.
func retag(v string, f func(tag string) string) string {
	at := tags(v)
	if at == nil {
		return v
	}
	var b strings.Builder
	from := 0
	for _, x := range at {
		b.WriteString(v[from:x[0]] + f(v[x[0]:x[1]]))
		from = x[1]
	}
	return b.String() + v[from:]
}

func untagged(v string) string { return retag(v, func(string) string { return "" }) }

// each are the n neighbours that are written as one, if that has the numbers of all of them.
func each(v string, n int) (vs []string) {
	at := tags(v)
	if n < 2 || !slices.ContainsFunc(at, func(x [2]int) bool { return strings.Count(v[x[0]:x[1]], "/") == n-1 }) {
		return nil
	}
	for i := range n {
		vs = append(vs, retag(v, func(tag string) string {
			if ids := strings.Split(tag[1:], "/"); len(ids) == n {
				return "#" + ids[i]
			}
			return tag
		}))
	}
	return
}

// objectsIn reads a value with numbers.
func objectsIn(v string) *seenIn {
	r := &reader{s: v}
	x := r.value("", 0)
	return &seenIn{untagged(v), x.short + unread(v[r.i:]), x.fields, x.vague, r.objs}
}

type reader struct {
	s    string
	i    int
	objs []found
}
type valueAt struct {
	short  string
	fields []fieldPart
	vague  []string
}

func (r *reader) take(n int) string {
	r.i += n
	return r.s[r.i-n : r.i]
}
func (r *reader) at(s string) bool { return strings.HasPrefix(r.s[r.i:], s) }

// rest is how much there is until the next element, or the end of what this one is in.
func (r *reader) rest() int { return valueEnd(r.s[r.i:]) }

// unread is text that isn't taken apart. With an object in it nobody knows whose the fields there are.
func unread(v string) string {
	if tags(v) != nil {
		return "…"
	}
	return v
}

// name is how long the name of a type is that starts here, if a { follows it. It can be such as Box<int[]> or
// struct { A int }, and one that a test names can have blanks.
func (r *reader) name() (n int, ok bool) {
	d := 0
	for i := r.i; i < len(r.s); i++ {
		switch c := r.s[i]; c {
		case '"':
			if d == 0 {
				return 0, false
			}
			i += quoteEnd(r.s[i:]) - 1
		case '{':
			if d == 0 && (i == r.i || r.s[i-1] != ' ') {
				return i - r.i, true
			}
			d++
		case '[', '(':
			d++
		case ']', ')', '}':
			if d--; d < 0 {
				return 0, false
			}
		case ',', ':':
			if d == 0 && i+1 < len(r.s) && r.s[i+1] == ' ' {
				return 0, false
			}
		}
	}
	return 0, false
}

func (r *reader) value(path string, deep int) valueAt {
	from, x, ok := r.i, valueAt{}, false
	if r.at("[") {
		x, ok = r.list(path, deep)
	} else if n, named := r.name(); named {
		x, ok = r.fields(n, path, deep)
	}
	if !ok {
		r.i = from
		return valueAt{short: unread(r.take(r.rest()))}
	} else if more := r.take(r.rest()); more != "" { // such as ×5
		return valueAt{short: x.short + unread(more)}
	}
	return x
}

func (r *reader) list(path string, deep int) (valueAt, bool) {
	had := len(r.objs)
	var short strings.Builder
	short.WriteString(r.take(1))
	for k := 0; !r.at("]"); k++ {
		at := func(k int) string { return path + "[" + strconv.Itoa(k) + "]" }
		end := r.i + r.rest()
		one, n := run(r.s[r.i:end])
		if all := each(one, n); all != nil {
			for i, s := range all {
				if i > 0 {
					short.WriteString(", ")
				}
				x := &reader{s: s}
				short.WriteString(x.value(at(k+i), deep+1).short)
				r.objs = append(r.objs, x.objs...)
			}
			r.i = end
		} else {
			short.WriteString(r.value(at(k), deep+1).short)
		}
		k += n - 1
		if r.at(", ") {
			short.WriteString(r.take(2))
		} else if !r.at("]") {
			r.objs = r.objs[:had]
			return valueAt{}, false
		}
	}
	short.WriteString(r.take(1))
	return valueAt{short: short.String()}, true
}

// fields reads a struct or a map, whose name has n bytes.
func (r *reader) fields(n int, path string, deep int) (valueAt, bool) {
	had := len(r.objs)
	name := r.take(n)
	o := found{path: path, deep: deep}
	some := false // it is an object, but nobody knows which one
	wrapped := false
	if m := tagged.FindStringSubmatchIndex(name); m != nil {
		o.id, _ = strconv.Atoi(name[m[2]:m[3]]) // 0 for those of several
		some = o.id == 0
		name = name[:m[0]]
	} else if in := "{" + name[strings.LastIndexByte(name, '.')+1:] + ": "; r.at(in + "#") {
		// X{X: #5{set: 1}} is an X with a field set. As X{set: 1} it would look like a set.
		if m := inner.FindStringSubmatch(r.s[r.i+len(in):]); m != nil {
			r.i += len(in) + len(m[0]) - 1
			o.id, _ = strconv.Atoi(m[1])
			some, wrapped = o.id == 0, true
		}
	}
	if o.typ = strings.TrimLeft(name, "&*"); o.id > 0 {
		r.objs = append(r.objs, o)
	}
	head := o.typ
	if some {
		head += " #?"
	} else if o.id == 0 && strings.HasPrefix(name, "&") {
		head = "&" + head
	}
	at := r.i
	if !r.body(&o, head) {
		r.objs = r.objs[:had]
		if o.id == 0 {
			return valueAt{}, false
		}
		// It was there, and that is all that is known.
		r.i = at + 1
		for r.i < len(r.s) && !r.at("}") {
			if r.i += valueEnd(r.s[r.i:]); r.at(", ") {
				r.i += 2
			} else if r.at("]") || r.at(")") {
				r.i++
			}
		}
		r.i = min(r.i+1, len(r.s))
		o.fields, o.vague, o.cut, o.short = nil, nil, true, o.typ+"{…}"
		r.objs = append(r.objs, o)
	}
	if wrapped && r.at("}") {
		r.i++
	}
	if o.id > 0 {
		r.objs[had] = o
		return valueAt{short: objectName(o.typ, o.id)}, true
	}
	if o.typ == "map" || o.cut || o.typ == "" && len(o.fields) == 1 { // the last is a value with its type, such as {set: [1, 2]}
		o.fields, o.vague = nil, nil
	}
	return valueAt{o.short, o.fields, o.vague}, true
}

// body reads what is in the braces.
func (r *reader) body(o *found, head string) bool {
	var short strings.Builder
	short.WriteString(head + r.take(1))
	for !r.at("}") {
		if r.at("…") {
			short.WriteString(r.take(r.rest()))
			o.cut = true
		} else {
			key := r.key()
			if key == "" {
				return false
			}
			in, sure := "."+key, true
			if o.typ == "map" { // an object is the same key, whatever is in it
				k := &reader{s: key}
				key = k.value(o.path+"[a key]", o.deep+1).short
				r.objs = append(r.objs, k.objs...)
				short.WriteString(key)
				if sure = distinct(key); !sure {
					if n := strings.IndexByte(key, '{'); n >= 0 {
						key = key[:n] + "{…}"
					}
					key = cut(key, 60)
				}
				key = "[" + key + "]"
				in = key
			} else if strings.ContainsAny(key, "{}[]\"") {
				return false
			} else {
				short.WriteString(key)
			}
			short.WriteString(r.take(2))
			x := r.value(o.path+in, o.deep+1)
			short.WriteString(x.short)
			if !sure {
				o.vague = append(o.vague, key)
			} else {
				o.fields = append(o.fields, fieldPart{key, "", x.short, x.fields == nil})
				for _, f := range x.fields {
					f.path, f.up = key+"."+f.path, strings.TrimSuffix(key+"."+f.up, ".")
					o.fields = append(o.fields, f)
				}
				for _, f := range x.vague {
					o.vague = append(o.vague, key+"."+f)
				}
			}
		}
		if r.at(", ") {
			short.WriteString(r.take(2))
		} else if !r.at("}") {
			return false
		}
	}
	short.WriteString(r.take(1))
	o.short = short.String()
	o.apart()
	return true
}

// apart leaves out the fields with a name that is there twice: which one is which nobody knows.
func (o *found) apart() {
	n := make(map[string]int, len(o.fields))
	for _, f := range o.fields {
		n[f.path]++
	}
	if len(n) == len(o.fields) {
		return
	}
	twice := map[string]bool{}
	for name, k := range n {
		if k > 1 {
			twice[name] = true
			o.vague = append(o.vague, name)
		}
	}
	slices.Sort(o.vague)
	o.fields = slices.DeleteFunc(o.fields, func(f fieldPart) bool { return amid(twice, f.path) })
}

// amid tells whether a field is one of those, or in one.
func amid(names map[string]bool, path string) bool {
	if len(names) == 0 {
		return false
	}
	for i := range len(path) {
		if path[i] == '.' && names[path[:i]] {
			return true
		}
	}
	return names[path]
}

// key reads what is before a ": ", which it leaves. It is empty if there is none.
func (r *reader) key() string {
	depth := 0
	for i := r.i; i < len(r.s); i++ {
		switch r.s[i] {
		case '"':
			i += quoteEnd(r.s[i:]) - 1
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			if depth--; depth < 0 {
				return ""
			}
		case ':':
			if depth == 0 && strings.HasPrefix(r.s[i:], ": ") {
				return r.take(i - r.i)
			}
		case ',':
			if depth == 0 && strings.HasPrefix(r.s[i:], ", ") {
				return ""
			}
		}
	}
	return ""
}

// objectName is such as Order #12. The names in Box<shop.Item> have dots, too.
func objectName(typ string, id int) string {
	n, _, _ := strings.Cut(typ, "<")
	return typ[strings.LastIndexByte(n, '.')+1:] + " #" + strconv.Itoa(id)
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
		if n == 0 { // which one isn't known
			return s
		}
		*most = max(*most, n+by)
		return strconv.Itoa(n + by)
	}
	for _, vs := range [][]string{e.In, e.Out} {
		for i, v := range vs {
			vs[i] = retag(v, func(tag string) string {
				ids := strings.Split(tag[1:], "/")
				for k := range ids {
					ids[k] = no(ids[k])
				}
				return "#" + strings.Join(ids, "/")
			})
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
	text, up    string
	leaf        bool
	since, last spot // where this value was seen first, and last
	round       int  // of the track, when it was
}
type track struct {
	Object
	fields map[string]*knownAs
	alt    map[string][]*knownAs // values that were seen beside those
	blind  map[string]bool
	vague  map[string]bool     // fields that nobody can tell from others, once they were seen
	whole  map[string]*allSeen // when all fields of the object were seen, or of a struct in it
	was    *found              // the last time that it was seen whole, where that was, and how often it was before
	at     spot
	round  int
	direct bool // it was passed, returned or held itself
	told   bool // an entry has all its fields
	inside int
	moves  int
}
type allSeen struct {
	spot
	round int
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
			x = &track{Object: Object{ID: id}, fields: map[string]*knownAs{}, alt: map[string][]*knownAs{}, blind: map[string]bool{},
				vague: map[string]bool{}, whole: map[string]*allSeen{}}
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
			if t.Objects.More++; len(x.blind) > 0 {
				t.Objects.Dim++
			}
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
			x, parts := of(id), append([]fieldPart{{"", "", s.in.short, s.in.fields == nil}}, s.in.fields...)
			if hidden {
				parts = []fieldPart{{"", "", redacted, true}}
			}
			at := spot{s.ObjectAt, s.g, s.from}
			if x.Seen == 0 {
				x.Entries = append(x.Entries, Entry{ObjectAt: s.ObjectAt, Kind: "first"})
			}
			see(id)
			x.settle()
			if !hidden {
				for _, name := range s.in.vague {
					x.mix(field + "." + name)
				}
			}
			for _, p := range parts {
				name := field
				if p.path != "" {
					name += "." + p.path
				}
				if up := strings.TrimSuffix(field+"."+p.up, "."); !amid(x.vague, name) {
					if p.path == "" {
						up = field[:max(0, strings.LastIndexByte(field, '.'))]
					}
					x.tell(at, fieldPart{name, up, p.text, p.leaf}, nil, true)
				}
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
	if x.was == nil {
		return
	}
	for _, k := range x.fields {
		if k.round == x.round {
			k.last = x.at
		}
	}
	for _, k := range x.whole {
		if k.round == x.round {
			k.spot = x.at
		}
	}
}

// drop forgets a field and all in it.
func (x *track) drop(path string) {
	delete(x.fields, path)
	x.dropIn(path)
}
func (x *track) dropIn(path string) {
	delete(x.whole, path)
	for name := range x.fields {
		if strings.HasPrefix(name, path+".") {
			delete(x.fields, name)
			delete(x.whole, name)
		}
	}
}

// mix notes that a field can't be told from others, from now on: later one of them can be gone, and which one nobody knows.
func (x *track) mix(name string) {
	if x.blind[name] = true; !x.vague[name] {
		x.vague[name] = true
		x.drop(name)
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
	if o.cut {
		x.blind[map[bool]string{true: moreKeys, false: moreFields}[o.typ == "map"]] = true
	}
	for _, name := range o.vague {
		x.mix(name)
	}
	there, whole := map[string]bool{}, map[string]*allSeen{}
	if !o.cut {
		whole[""] = &allSeen{at, x.round}
	}
	for _, p := range o.fields {
		if amid(x.vague, p.path) {
			continue
		}
		there[p.path] = true
		x.tell(at, p, x.whole[p.up], false)
		if !p.leaf {
			whole[p.path] = &allSeen{at, x.round}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(x.fields)) { // what a struct is in comes before it
		k := x.fields[name]
		if k == nil || there[name] || k.text == "" || whole[k.up] == nil {
			continue
		}
		x.tell(at, fieldPart{name, k.up, "", true}, nil, false)
	}
	maps.Copy(x.whole, whole)
	x.was, x.at = o, at
}

// add takes a change, as long as there is room.
func (x *track) add(e Entry) {
	if x.moves++; x.moves > maxChanges {
		x.Left++
		return
	}
	x.Entries = append(x.Entries, e)
}

// tell takes the value of one field, and says if it isn't what it was. whole is when it wasn't there, if that was seen.
func (x *track) tell(at spot, p fieldPart, whole *allSeen, set bool) {
	e := Entry{ObjectAt: at.ObjectAt, Kind: "changed", Field: p.path, New: cut(p.text, maxPart)}
	if set {
		e.Kind = "set"
	}
	now := &knownAs{p.text, p.up, p.leaf, at, at, x.round}
	if set {
		now.round = -1
	}
	if text := p.text; p.leaf && !distinct(text) || !p.leaf && !distinct(kindOf(text)) {
		x.blind[p.path] = true
	}
	k := x.fields[p.path]
	if k == nil {
		x.fields[p.path] = now
		if whole != nil && whole.Q == at.Q { // one place can't tell what came first
			x.blind[p.path] = true
		} else if whole != nil {
			from := whole.ObjectAt
			e.From, e.Mixed = &from, at.beside(whole.spot)
			x.add(e)
		} else if set && p.leaf {
			e.Blind = !distinct(p.text)
			x.add(e)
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
			x.add(e)
		}
		if set || !distinct(k.text) {
			x.fields[p.path] = now
		}
		return
	}
	last, alt := k.last, x.alt[p.path]
	delete(x.alt, p.path)
	x.fields[p.path] = now
	if k.leaf != p.leaf || !p.leaf {
		x.dropIn(p.path)
	}
	if last.Q == at.Q {
		x.blind[p.path] = true
		return
	}
	if at.beside(last) { // that one can have been read later than this one
		last = k.since
		x.alt[p.path] = append(alt, k)
	}
	e.Old, e.New = apartIn(k.text, p.text, maxPart)
	e.From = &last.ObjectAt
	e.Mixed = at.beside(k.since) || slices.ContainsFunc(alt, func(o *knownAs) bool { return compared(o.text, p.text) != "differs" })
	x.add(e)
}

// kindOf is the type of a struct.
func kindOf(s string) string { n, _, _ := strings.Cut(s, "{"); return n }

// allThere tells whether all of a value is there. The text in a string says nothing.
func allThere(v string) bool {
	return !outsideText(v, func(s string, _ bool) bool { return strings.HasPrefix(s, "…") || strings.HasPrefix(s, "‹") })
}

// distinct tells whether the same text means the same value. Two functions or channels look alike, and so do pointers to
// what has no number.
func distinct(v string) bool {
	return !outsideText(v, func(s string, begins bool) bool {
		if s[0] == '&' || strings.HasPrefix(s, "#?") || strings.HasPrefix(s, "…") || strings.HasPrefix(s, "‹") {
			return true
		}
		if !begins {
			return false
		}
		if x, ok := strings.CutPrefix(s, "func"); ok && (x == "" || strings.ContainsRune(",]})", rune(x[0])) || strings.HasPrefix(x, " ×")) {
			return true
		}
		return strings.HasPrefix(s, "chan ") || strings.HasPrefix(s, "chan<- ") || strings.HasPrefix(s, "<-chan ") || strings.HasPrefix(s, "unsafe.Pointer")
	})
}

// outsideText asks at each place of a value that isn't in a string. begins is true where an element or a field can.
func outsideText(v string, is func(s string, begins bool) bool) bool {
	for i := 0; i < len(v); i++ {
		if v[i] == '"' {
			i += quoteEnd(v[i:]) - 1
		} else if is(v[i:], i == 0 || v[i-1] == '[' || v[i-1] == '{' || v[i-1] == ' ' && i > 1 && (v[i-2] == ',' || v[i-2] == ':')) {
			return true
		}
	}
	return false
}

// compared says whether two values are the same, or differ, or whether that is unknown: something is cut or redacted, or
// looks like others.
func compared(a, b string) string {
	x, y := allThere(a), allThere(b)
	switch {
	case a == b && distinct(a):
		return "same"
	case a == b:
		return "unknown"
	case a == "" || b == "":
		return "differs"
	case x && y:
		if couldBe(a, b) {
			return "unknown"
		}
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
			if w, ok := q[k]; ok && !isSeveral(v) && !isSeveral(w) && compared(v, w) == "differs" { // of keys that look the same, some may be cut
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

// couldBe tells whether two values can be the same though their texts differ: one names an object that the other only knows
// as one of its type, or a map or a set with objects has them in another order, which can come from what is in them.
func couldBe(a, b string) bool {
	if a == b {
		return true
	}
	if !strings.Contains(a+b, " #") {
		return false
	}
	s, t := parts(untyped(a)), parts(untyped(b))
	if n, m := nameOf(a), nameOf(b); n != "" && n == m {
		some := func(v string) bool { _, x, _ := strings.Cut(v, " #"); return x[0] == '?' }
		if some(a) != some(b) {
			return true
		}
	}
	if s == nil || t == nil || kindOf(a) != kindOf(b) && (a[0] != '[' || b[0] != '[') {
		return false
	}
	if a[0] == '[' {
		var x, y string
		for i, j, n, m := 0, 0, 0, 0; ; { // through the runs of both
			if n == 0 && i < len(s) {
				x, n = run(s[i])
				i++
			}
			if m == 0 && j < len(t) {
				y, m = run(t[j])
				j++
			}
			if n == 0 || m == 0 {
				return n == m
			}
			if !couldBe(x, y) {
				return false
			}
			k := min(n, m)
			n, m = n-k, m-k
		}
	}
	if len(s) != len(t) {
		return false
	}
	if kindOf(a) == "map" {
		if x, y := slices.Sorted(slices.Values(s)), slices.Sorted(slices.Values(t)); slices.Equal(x, y) {
			return true
		}
	}
	p, q := pairs(s), pairs(t)
	for k, v := range p {
		w, ok := q[k]
		if !ok {
			return false
		}
		if isSeveral(v) || isSeveral(w) {
			if v != w && !strings.Contains(v+w, " #") {
				return false
			}
			continue // nothing tells which key had which object
		}
		if !couldBe(v, w) {
			x, y := parts(v), parts(w) // {set: [A #1, A #2]}
			if len(p) > 1 || kindOf(a) != "" || x == nil || y == nil || v[0] != '[' || w[0] != '[' ||
				!slices.Equal(slices.Sorted(slices.Values(x)), slices.Sorted(slices.Values(y))) {
				return false
			}
		}
	}
	return p != nil && q != nil && len(p) == len(q)
}

// nameOf is the type of an object that a text names, as in Order #12, or empty.
func nameOf(v string) string {
	if n := strings.Index(v, " #"); n > 0 && !strings.ContainsAny(v[:n], "{[\"") {
		return v[strings.LastIndexByte(v[:n], '.')+1 : n]
	}
	return ""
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
	if o := t.Objects; o.Dim < 0 || o.Dim > o.More {
		return fmt.Errorf("objects.dim is %d, of %d", o.Dim, o.More)
	}
	seen := map[int]bool{}
	for i, o := range t.Objects.List {
		if o.More < 0 || o.Left < 0 {
			return fmt.Errorf("objects.list[%d]: more is %d and left %d", i, o.More, o.Left)
		}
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

// doubt says what the number of changes doesn't.
func (o *Object) doubt() (s string) {
	if o.Left > 0 {
		s = fmt.Sprintf(" and %d more that were left out", o.Left)
	}
	if o.Blind != nil {
		s += ", some can be missing"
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
	shown, still, doubt := 0, 0, 0
	for i := range t.Objects.List {
		o := &t.Objects.List[i]
		if kind != "" && o.Type != kind && !strings.HasSuffix(o.Type, "."+kind) {
			continue
		}
		n := o.changes()
		if !all && !slices.ContainsFunc(o.Entries, Entry.tells) {
			if still++; o.Blind != nil {
				doubt++
			}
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
		fmt.Printf("%s  %s%s, seen %s%s, first %s%s\n", o.name(), count(n, "change", "changes"), o.doubt(), count(o.Seen, "time", "times"), less, t.where(o.Entries[0].ObjectAt), first)
	}
	if shown == 0 {
		fmt.Println("No such object was seen to change.")
	}
	if still > 0 {
		fmt.Printf("%s without a change that was seen.%s List them with history -all.\n", count(still, "object", "objects"), inDoubt(doubt))
	}
	if n := t.Objects.More; n > 0 {
		fmt.Printf("%s only seen inside others and never seen to change, so there is no history.%s\n", count(n, "more was", "more were"), inDoubt(t.Objects.Dim))
	}
	if n := t.Objects.Over; n > 0 {
		fmt.Printf("%s left out, whatever their type, because a recording keeps the histories of %d objects. Nothing here tells whether they changed.\n", count(n, "more object was", "more objects were"), maxObjects)
	}
	if n := t.Objects.Full; n > 0 {
		fmt.Printf("The recorder stopped numbering objects after %d. Those that came later have no history, and nothing counts them: one that isn't listed can have been there, and changed.\n", n)
	}
}

func inDoubt(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" In %d of them changes can be missing.", n)
}

// printHistory says what is known of an object, and only that.
func (t *Trace) printHistory(o *Object, all bool) {
	fmt.Printf("%s: seen %s, %s%s\n", o.name(), count(o.Seen, "time", "times"), count(o.changes(), "change", "changes"), o.doubt())
	fmt.Println("It is only seen where a call begins or ends and where a line sets a variable. A change says which line set the new value, or between which places nobody knows what did. The old value is the one that was seen last: something else can have changed it since.")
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
				fmt.Printf("  set       %s: %s, by %s. It is cut, redacted or looks like others, so whether it changed is unknown\n", e.Field, is, line)
			case e.From == nil:
				fmt.Printf("  set       %s: %s, by %s. What it was before wasn't seen\n", e.Field, is, line)
			default:
				fmt.Printf("  set       %s: %s, by %s\n", e.Field, is, line)
				fmt.Printf("            last seen as %s %s\n", was, t.where(*e.From))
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
		fmt.Printf("Changes can be missing, as these are cut, redacted or look like others (functions, channels, pointers to plain values, two of the same name): %s\n", strings.Join(o.Blind, ", "))
	}
	if inside > 0 && !all {
		fmt.Printf("It was passed %s as a part of something else: history -all %d\n", count(inside+o.More, "time", "times"), o.ID)
	}
	if o.More > 0 {
		fmt.Printf("Left out: %s where it was only a part of something else, because a history keeps %d of them. No change is left out for that.\n", count(o.More, "more place", "more places"), maxInside)
	}
	if o.Left > 0 {
		fmt.Printf("Left out: %s after these, because a history keeps %d of them.\n", count(o.Left, "more change", "more changes"), maxChanges)
	}
}
