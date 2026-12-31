package main

import (
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// The start page of serve: the recordings and reviews in some folders. A page asks for one by an
// id that means something only here, so it can't name a file. Which folder agents may read is
// decided for each file on its own, as if serve had been started with it.

const (
	deepest      = 4                  // folders below the one that was named
	maxDirs      = 3000               // folders to look into
	maxNames     = 5000               // of a folder's entries
	maxCards     = 500                // recordings to list
	maxLook      = 3 * time.Second    // for all of it. The next time goes on, as what was read is remembered, and what wasn't yet is read on
	maxOpen      = 2                  // recordings to hold in memory
	maxField     = 1 << 20            // bytes of a title or the like
	maxSource    = 8 << 20            // bytes of a source file
	maxRecording = 4 << 30            // bytes of a trace or a review that was found
	day          = "2006-01-02 15:04" // as record writes it
)

// Folders with other people's files or with what a build made.
var heavy = []string{"node_modules", "vendor", "build", "dist", "target", "venv", "__pycache__"}

type server struct {
	self, work        string
	bins              map[string]string
	host, token, once string
	start             string // the path of the first page
	runs              chan struct{}
	desk              *machine // for tests: where editors are, instead of here
	here, home        string   // where codetrace was started, and what is never one project
	places            []string // folders and files to list

	lock   sync.Mutex // of what follows, and of once
	files  map[string]*chat
	recent []*chat // that are in memory, the last one at the end

	behaving sync.Mutex // one page of a function at a time

	looking sync.Mutex // of what follows
	known   map[string]glanced
	reads   map[string]*reading // that aren't over, or that nobody has asked for since
}

// reading is a look into a file. It goes on when the list can't wait for it any longer: started anew each time, a large file would never get there.
type reading struct {
	glanced
	err  error
	stop context.CancelFunc
	done chan struct{}
}
type glanced struct {
	size int64
	mod  time.Time
	card *card // none if it's something else
}

// card is what the list says of a file.
type card struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"` // trace, review, path or changes
	Title    string         `json:"title"`
	Name     string         `json:"name"` // where it is
	Project  string         `json:"project"`
	Lang     string         `json:"lang"`
	Date     string         `json:"date"`
	Git      *Git           `json:"git"`
	Calls    int            `json:"calls"`
	Steps    int            `json:"steps"`            // of a path the stops
	States   map[string]int `json:"states,omitempty"` // of changed functions
	Findings map[string]int `json:"findings"`         // by severity
	Proven   int            `json:"proven"`           // as the file says
	Changed  int            `json:"changed"`          // files that aren't as they were recorded, or -1 if nobody looked
	Closed   string         `json:"closed"`           // why agents and editors stay out
	Bad      string         `json:"bad"`              // why it can't be opened
	In       string         `json:"in"`               // the project whose map leads to it
	Do       string         `json:"do"`               // what helps then

	root, command string
	base, head    Side // of changes
	sums          map[string]string
}
type shelf struct {
	Projects []indexedProject `json:"projects"` // see atlas_serve.go
	Cards    []card           `json:"cards"`
	Cut      bool             `json:"cut"` // there may be more
	Places   []string         `json:"places"`
}

// book is a file that the pages can ask for. In a folder, no link leads out of it.
func (s *server) book(path, folder string) *chat {
	key := path
	if p, err := filepath.EvalSymlinks(path); err == nil {
		key = p
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	for _, c := range s.files {
		if c.key == key {
			return c
		}
	}
	c := &chat{server: s, id: secretKey()[:16], key: key, path: path, folder: folder, sessions: map[string]string{}}
	s.files[c.id] = c
	return c
}

// again starts over with a file that has become another recording. Answers that run keep the old one.
func (s *server) again(c *chat) *chat {
	n := &chat{server: s, id: c.id, key: c.key, path: c.path, folder: c.folder, dir: c.dir, sessions: map[string]string{}}
	s.lock.Lock()
	defer s.lock.Unlock()
	s.files[c.id] = n
	s.recent = slices.DeleteFunc(s.recent, func(x *chat) bool { return x == c })
	return n
}

func (s *server) find(id string) *chat {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.files[id]
}

// keep holds the files that were opened last in memory, and lets go of the others.
func (s *server) keep(c *chat) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.recent = append(slices.DeleteFunc(s.recent, func(x *chat) bool { return x == c }), c)
	for len(s.recent) > maxOpen && len(s.runs) == 0 {
		s.recent[0].drop()
		s.recent = slices.Delete(s.recent, 0, 1)
	}
}

func (c *chat) drop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at.copy != "" {
		os.Remove(c.at.copy)
	}
	c.at = edition{}
}

// read takes the file as it is now.
func (c *chat) read() ([]byte, error) {
	f, err := c.open()
	if err != nil {
		return nil, err
	}
	return readAll(f, c.path, maxRecording)
}

// open opens the file. One that was only found can be anything, unlike one that the user named.
func (c *chat) open() (*os.File, error) {
	if c.folder == "" {
		return os.Open(c.path)
	}
	rel, err := filepath.Rel(c.folder, c.path)
	if err != nil {
		return nil, err
	}
	return openInside(c.folder, rel, maxRecording)
}

// list looks at the folders as they are now.
func (s *server) list() shelf {
	s.looking.Lock()
	defer s.looking.Unlock()
	out, until, seen, disk := shelf{Projects: s.projects(), Cards: []card{}, Places: s.places}, time.Now().Add(maxLook), map[string]bool{}, map[string]string{}
	when := map[string]time.Time{}
	add := func(path, folder string, size int64, mod time.Time) {
		c := s.book(path, folder)
		if seen[c.key] {
			return
		}
		seen[c.key] = true
		g, ok := s.known[c.key]
		if !ok || g.size != size || !g.mod.Equal(mod) {
			if time.Now().After(until) {
				out.Cut = true
				return
			}
			var err error
			if g, err = s.look(c, size, mod, until); err != nil {
				out.Cut = out.Cut || errors.Is(err, errLate)
				return
			}
			s.known[c.key] = g
		}
		if g.card == nil {
			return
		}
		if len(out.Cards) == maxCards {
			out.Cut = true
			return
		}
		x := *g.card
		x.ID, x.Name, x.Changed = c.id, path, -1
		if rel, err := filepath.Rel(s.here, path); err == nil && filepath.IsLocal(rel) {
			x.Name = filepath.ToSlash(rel)
		}
		if x.Kind == "path" {
			x.Do = "codetrace guide path"
			if p, err := loadPath(path); err == nil {
				if dir, err := p.module(); err == nil {
					if i := slices.IndexFunc(out.Projects, func(p indexedProject) bool { return p.Dir == dir }); i >= 0 {
						x.In = out.Projects[i].ID
					}
				}
			}
		} else if x.Bad != "" {
			x.Do = x.redo(s.here, x.Name)
		} else if root, err := readable(c.dir, x.root, s.here, s.home); err != nil {
			x.Closed = err.Error()
		} else {
			x.Changed = x.moved(root, disk, until)
			if i := slices.IndexFunc(out.Projects, func(p indexedProject) bool { return p.Dir == root }); i >= 0 && x.Kind == "changes" {
				x.In = out.Projects[i].ID
			}
		}
		if t, err := time.ParseInLocation(day, x.Date, time.Local); err == nil {
			mod = t
		}
		x.Date = mod.Format(day)
		when[x.ID] = mod
		out.Cards = append(out.Cards, x)
	}
	dirs := 0
	for _, p := range s.places {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if !st.IsDir() {
			if st.Mode().IsRegular() {
				add(p, "", st.Size(), st.ModTime())
			}
			continue
		}
		type level struct {
			dir  string
			deep int
		}
		for next := []level{{p, 0}}; len(next) > 0; next = next[1:] {
			if dirs++; dirs > maxDirs || time.Now().After(until) {
				out.Cut = true
				break
			}
			d, err := os.Open(next[0].dir)
			if err != nil {
				continue
			}
			es, _ := d.ReadDir(maxNames)
			if len(es) == maxNames {
				out.Cut = true
			}
			d.Close()
			slices.SortFunc(es, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
			for _, e := range es {
				path := filepath.Join(next[0].dir, e.Name())
				switch {
				case e.IsDir():
					if next[0].deep < deepest && !strings.HasPrefix(e.Name(), ".") && !slices.Contains(heavy, e.Name()) {
						next = append(next, level{path, next[0].deep + 1})
					}
				case e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".json"): // a link is neither
					if i, err := e.Info(); err == nil {
						add(path, p, i.Size(), i.ModTime())
					}
				}
			}
		}
	}
	late := func(c card) int { return map[bool]int{false: 1}[c.Kind == "path"] } // a path is where to begin
	slices.SortStableFunc(out.Cards, func(a, b card) int {
		return cmp.Or(late(a)-late(b), when[b.ID].Compare(when[a.ID]))
	})
	return out
}

// moved counts the files that aren't what was recorded any more.
func (c card) moved(root string, disk map[string]string, until time.Time) (n int) {
	if c.sums == nil {
		return -1
	}
	for name, sum := range c.sums {
		p := filepath.Join(root, filepath.FromSlash(name))
		is, ok := disk[p]
		if !ok {
			if time.Now().After(until) {
				return -1
			}
			if b, err := readInside(root, name, maxSource); err == nil {
				is = sumOf(b)
			}
			disk[p] = is
		}
		if is != sum {
			n++
		}
	}
	return n
}
func sumOf(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

var goCommand = regexp.MustCompile("^go test -run ([^ ]+) ([^ ]+)$")

// redo is the command that makes a recording again. What the file says goes into quotes, as it can be anyone's.
func (c card) redo(here, name string) string {
	if c.Kind == "review" {
		return "codetrace guide review"
	}
	if c.Kind == "changes" {
		return "codetrace changes -t " + inShell(name)
	}
	m := goCommand.FindStringSubmatch(c.command)
	if m == nil || strings.ContainsFunc(c.command+c.root, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return "codetrace record -run TEST -o " + inShell(name)
	}
	s := "codetrace record -run " + inShell(m[1]) + " -pkg " + inShell(m[2])
	if c.root != "" && c.root != here {
		s += " -dir " + inShell(c.root)
	}
	return s + " -o " + inShell(name)
}

var harmless = regexp.MustCompile("^[A-Za-z0-9_@%+=:,./-]+$")

func inShell(s string) string {
	if harmless.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var (
	errLate  = errors.New("there was no time left")
	errOther = errors.New("it's something else")
	errOld   = errors.New("it was made by another version of codetrace")
	errCut   = errors.New("it ends in the middle, so it was cut off or is still being written")
	errOdd   = errors.New("it's damaged")
)

// look waits for a glance at a file, which it starts unless one runs that is about the file as it is now.
func (s *server) look(c *chat, size int64, mod, until time.Time) (glanced, error) {
	r := s.reads[c.key]
	if r != nil && (r.size != size || !r.mod.Equal(mod)) {
		r.stop()
		r = nil
	}
	if r == nil {
		ctx, stop := context.WithCancel(context.Background())
		r = &reading{glanced: glanced{size: size, mod: mod}, stop: stop, done: make(chan struct{})}
		s.reads[c.key] = r
		go func() {
			defer close(r.done)
			defer func() {
				if x := recover(); x != nil { // here it would end the server, and not only an answer
					r.err = fmt.Errorf("%v", x)
				}
			}()
			r.card, r.err = s.glance(ctx, c)
		}()
	}
	select {
	case <-r.done:
	case <-time.After(time.Until(until)):
		return glanced{}, errLate
	}
	r.stop()
	delete(s.reads, c.key)
	return r.glanced, r.err
}

// glance reads what the list needs, and nothing of it stays in memory but that. It fails only if it has to be tried again.
func (s *server) glance(ctx context.Context, b *chat) (c *card, err error) {
	f, err := b.open()
	if errors.Is(err, errHuge) {
		return &card{Kind: "trace", Bad: "it's too large to open"}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<16)
	if b, _ := r.Peek(200); isPath(b) {
		if b, err = io.ReadAll(io.LimitReader(r, maxPath)); err != nil {
			return nil, err
		}
		return pathCard(b), nil
	}
	c = &card{}
	switch err := c.fill(&jsonReader{Reader: r, ctx: ctx}); {
	case errors.Is(err, errLate):
		return nil, err
	case errors.Is(err, errOther) || c.Kind == "":
		return nil, nil
	case err != nil:
		c.Bad = err.Error()
	case c.Kind == "trace" && c.Calls == 0:
		c.Bad = "it has no calls"
	case c.Kind == "review" && len(c.Findings) == 0:
		c.Bad = "it has no findings yet"
	}
	return c, nil
}

// fill knows a file by how it begins: codetrace writes the version first and then the title.
func (c *card) fill(r *jsonReader) (err error) {
	defer func() {
		switch x := recover().(type) {
		case nil:
		case trouble:
			err = x.error
		default:
			panic(x)
		}
	}()
	n, kind, fits := 0, "", false
	r.object(func(key string) {
		switch n++; {
		case n == 1:
			v := 0
			r.into(&v)
			if kind, fits = "trace", v == version || v == 3; key == "review" {
				kind, fits = "review", v == reviewVersion || v == 2
			} else if key == "changes" {
				kind, fits = "changes", v == changesVersion
			} else if key != "version" {
				panic(trouble{errOther})
			}
			return
		case n == 2:
			if key != "title" {
				panic(trouble{errOther})
			}
			c.Kind = kind
			r.into(&c.Title)
			return
		}
		switch key {
		case "base":
			r.into(&c.base)
		case "head":
			var h Side
			if r.into(&h); h.Commit != "" {
				c.head = h
				c.Git = &Git{Commit: h.Commit, Subject: h.Subject, Dirty: h.Tree}
			}
		case "fns":
			if !fits {
				panic(trouble{errOld})
			}
			if c.Kind != "changes" {
				r.value(0)
				return
			}
			c.States = map[string]int{}
			r.list(func() {
				r.object(func(key string) {
					if key != "state" {
						r.value(0)
						return
					}
					s := ""
					r.into(&s)
					c.States[s]++
				})
			})
		case "root":
			r.into(&c.root)
			c.Project = filepath.Base(filepath.FromSlash(c.root))
		case "command":
			r.into(&c.command)
		case "date":
			r.into(&c.Date)
		case "git":
			r.into(&c.Git)
		case "lang":
			var l struct{ Name string }
			r.into(&l)
			c.Lang = l.Name
		case "check", "files", "findings", "nodes":
			if !fits {
				panic(trouble{errOld})
			}
			if key == "check" || c.Kind == "changes" {
				r.value(0)
				return
			}
			switch key {
			case "files":
				c.sums = map[string]string{}
				r.object(func(name string) {
					src := ""
					if b := r.value(2 * maxSource); b != nil && json.Unmarshal(b, &src) == nil {
						c.sums[name] = sumOf([]byte(src))
					}
				})
			case "findings":
				c.Findings = map[string]int{}
				r.list(func() { c.finding(r) })
			case "nodes":
				r.list(func() { r.value(0); c.Calls++ })
			}
		case "notes":
			if c.Kind == "changes" { // sentences
				r.value(0)
				return
			}
			r.object(func(key string) {
				if key == "story" {
					r.list(func() { r.value(0); c.Steps++ })
				} else {
					r.value(0)
				}
			})
		default:
			r.value(0)
		}
	})
	if c.Kind == "" {
		return errOther
	}
	if !fits {
		return errOld
	}
	return nil
}

func (c *card) finding(r *jsonReader) {
	severity := ""
	r.object(func(key string) {
		switch key {
		case "severity":
			r.into(&severity)
		case "proof":
			r.object(func(key string) {
				switch key {
				case "proven":
					ok := false
					if r.into(&ok); ok {
						c.Proven++
					}
				case "git":
					var g *Git
					if r.into(&g); g != nil {
						c.Git = g
					}
				case "adapter":
					by := ""
					r.into(&by)
					if id, ok := strings.CutSuffix(by, ", built in"); ok {
						for _, l := range known() {
							if l.ID == id {
								c.Lang = l.Name
							}
						}
					}
				default:
					r.value(0)
				}
			})
		default:
			r.value(0)
		}
	})
	if !slices.Contains([]string{"high", "medium", "low"}, severity) {
		severity = "other"
	}
	c.Findings[severity]++
}

// jsonReader goes through JSON and keeps only what it's asked for, as a recording can have a
// hundred megabytes. It's lenient: opening the file checks all of it. It panics with trouble.
type jsonReader struct {
	*bufio.Reader
	ctx context.Context
	n   int
}
type trouble struct{ error }

func (r *jsonReader) byte() byte {
	b, err := r.ReadByte()
	if errors.Is(err, io.EOF) {
		panic(trouble{errCut})
	}
	if err != nil {
		panic(trouble{err})
	}
	if r.n++; r.n&(1<<20-1) == 0 && r.ctx.Err() != nil {
		panic(trouble{errLate})
	}
	return b
}

func (r *jsonReader) next() byte {
	for {
		if b := r.byte(); b != ' ' && b != '\n' && b != '\t' && b != '\r' {
			return b
		}
	}
}

// value is the next value, or nothing if it's longer than max.
func (r *jsonReader) value(max int) []byte {
	var out []byte
	put := func(b byte) byte {
		if len(out) <= max && max > 0 {
			out = append(out, b)
		}
		return b
	}
	text := func() {
		for {
			switch put(r.byte()) {
			case '\\':
				put(r.byte())
			case '"':
				return
			}
		}
	}
	switch put(r.next()) {
	case '"':
		text()
	case '{', '[':
		for deep := 1; deep > 0; {
			switch put(r.byte()) {
			case '"':
				text()
			case '{', '[':
				deep++
			case '}', ']':
				deep--
			}
		}
	default:
		for {
			b := r.byte()
			if strings.IndexByte(",]} \n\t\r", b) >= 0 {
				r.UnreadByte()
				break
			}
			put(b)
		}
	}
	if len(out) > max {
		return nil
	}
	return out
}

// into decodes the next value. One of another kind, or a very long one, is left out.
func (r *jsonReader) into(to any) {
	if b := r.value(maxField); b != nil {
		json.Unmarshal(b, to)
	}
}

// each goes through an object or a list. Instead of one there can be null.
func (r *jsonReader) each(open, end byte, f func()) {
	switch r.next() {
	case open:
	case 'n':
		r.value(0)
		return
	default:
		panic(trouble{errOdd})
	}
	for {
		switch r.next() {
		case end:
			return
		case ',':
		default:
			r.UnreadByte()
			f()
		}
	}
}
func (r *jsonReader) list(f func()) { r.each('[', ']', f) }
func (r *jsonReader) object(f func(key string)) {
	r.each('{', '}', func() {
		key := ""
		if b := r.value(maxField); json.Unmarshal(b, &key) != nil || r.next() != ':' {
			panic(trouble{errOdd})
		}
		f(key)
	})
}

// listPage is the start page. note says why it's shown instead of what was asked for.
func (s *server) listPage(note string) string {
	p, ok := put(viewer, "shelf", map[string]any{"list": s.list(), "note": note})
	if before, after, found := strings.Cut(p, csp); ok && found {
		p = before + servedCSP + after
		if p, err := pageFrom(p, "Recordings", nil, nil); err == nil {
			return p
		}
	}
	return "The built-in viewer is damaged."
}

// put fills one of the page's elements for data.
func put(page, id string, v any) (string, bool) {
	before, after, ok := strings.Cut(page, `id="`+id+`">null`)
	return before + `id="` + id + `">` + jsonText(v) + after, ok
}

// show answers with the start page, its list as data, or the page of a file.
func (s *server) show(w http.ResponseWriter, what string) {
	h := w.Header()
	if what == "list" {
		h.Set("Content-Type", "application/json")
		io.WriteString(w, jsonText(s.list()))
		return
	}
	h.Set("Content-Security-Policy", servedCSP+"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("Content-Type", "text/html; charset=utf-8")
	if what == "" {
		io.WriteString(w, s.listPage(""))
		return
	}
	c := s.find(what)
	if c == nil {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, s.listPage("This address is from an earlier start of codetrace serve, or not from here."))
		return
	}
	p, err := c.page()
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, s.listPage("It can't be opened: "+err.Error()+"."))
		return
	}
	s.keep(c)
	io.WriteString(w, p)
}
