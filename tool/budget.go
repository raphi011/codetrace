package main

import (
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
)

// A small file can name a long value a million times, or hold a million empty calls in a few packed
// bytes. So before one is read, its JSON is gone through once to see what it will take. That keeps nothing.

// budget is what is left for a file. Without one there is no limit, for what this machine recorded.
type budget struct {
	memory int64
	named  int64 // the length of all values, each as often as calls name it: they are read that often
	work   int64 // steps that grow with the square of what is in the file
}

var errMuch = errors.New("it would take far more memory or time than a recording of this size does, so it wasn't read")

// budgetFor is far above what real recordings take.
func budgetFor(size int, packed bool) *budget {
	times, most := int64(16), int64(1)<<40
	if packed {
		times, most = 100, 1<<30
	}
	return &budget{min(300<<20+times*int64(size), most), 1 << 30, 1e10}
}

func spend(left *int64, n int64) error {
	if *left -= n; *left < 0 || n < 0 {
		return errMuch
	}
	return nil
}

// weigh takes from b what a JSON value needs once it is read as to, and tells how long it is.
// What isn't JSON is left to who reads it.
func (b *budget) weigh(r io.Reader, to any) (n int64, err error) {
	w := &weigher{r: r, b: b, buf: make([]byte, 64<<10), known: map[reflect.Type]*shape{}}
	defer func() {
		if x := recover(); x != nil {
			e, ok := x.(trouble)
			if !ok {
				panic(x)
			}
			err = e.error
		}
	}()
	w.value(w.next(), w.shape(reflect.TypeOf(to)))
	w.pay()
	return w.read - int64(w.n-w.i), nil
}

type weigher struct {
	r     io.Reader
	b     *budget
	buf   []byte
	i, n  int
	read  int64
	owed  int64
	deep  int
	known map[reflect.Type]*shape
}

// shape is what the reader of JSON makes of a value.
type shape struct {
	each   int64 // for each element of a list or a map
	more   int64 // what a pointer leads to
	fields map[string]*shape
	in     *shape
}

func (w *weigher) shape(t reflect.Type) *shape {
	if t == reflect.TypeFor[Trace]() { // it has more in a file
		t = reflect.TypeFor[wireTrace]()
	}
	if s := w.known[t]; s != nil {
		return s
	}
	s := &shape{}
	w.known[t] = s
	switch t.Kind() {
	case reflect.Pointer:
		*s = *w.shape(t.Elem())
		s.more += 2 * int64(t.Elem().Size())
	case reflect.Slice:
		s.in, s.each = w.shape(t.Elem()), 2*int64(t.Elem().Size())+16 // it grows by copying
	case reflect.Array:
		s.in = w.shape(t.Elem())
	case reflect.Map:
		s.in, s.each = w.shape(t.Elem()), 2*int64(t.Key().Size()+t.Elem().Size())+32
	case reflect.Struct:
		s.fields = map[string]*shape{}
		var parts []reflect.Type
		for i := range t.NumField() {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if f.Anonymous && name == "" {
				parts = append(parts, f.Type)
			} else if f.IsExported() && name != "-" {
				if name == "" {
					name = f.Name
				}
				s.fields[name] = w.shape(f.Type)
			}
		}
		for _, p := range parts { // the outer field wins
			for name, x := range w.shape(p).fields {
				if s.fields[name] == nil {
					s.fields[name] = x
				}
			}
		}
	}
	return s
}

// field finds a field as the reader does, in any case and with escapes.
func (s *shape) field(key []byte) *shape {
	if x := s.fields[string(key)]; x != nil {
		return x
	}
	var name string
	if json.Unmarshal([]byte("\""+string(key)+"\""), &name) == nil {
		for f, x := range s.fields {
			if strings.EqualFold(f, name) {
				return x
			}
		}
	}
	return nil
}

func (w *weigher) pay() {
	if err := spend(&w.b.memory, w.owed); err != nil {
		panic(trouble{err})
	}
	w.owed = 0
}

func (w *weigher) byte() byte {
	for w.i == w.n {
		w.pay()
		n, err := w.r.Read(w.buf)
		if w.i, w.n = 0, n; n == 0 && err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			panic(trouble{err})
		}
		w.read += int64(n)
		w.owed += int64(n)
	}
	w.i++
	return w.buf[w.i-1]
}

func (w *weigher) next() byte {
	for {
		if b := w.byte(); b != ' ' && b != '\n' && b != '\t' && b != '\r' {
			return b
		}
	}
}

// text goes through a string whose quote was read. It returns the start of a key: no field is
// longer, even with each letter escaped.
func (w *weigher) text(isKey bool) (key []byte) {
	keep := func(b byte) {
		if isKey && len(key) < 200 {
			key = append(key, b)
		}
	}
	for {
		b := w.byte()
		if b == '"' {
			return
		}
		w.owed++
		if keep(b); b >= 0x80 {
			w.owed += 2 // it can become an escape
		} else if b == '\\' {
			b = w.byte()
			if keep(b); b == 'n' || b == 'u' && !isKey && w.lineEnd() {
				w.owed += 60 // source is split into lines
			}
		}
	}
}

// lineEnd tells whether an escape that gives a character's number is that of a line's end.
func (w *weigher) lineEnd() bool {
	for _, want := range []byte("000a") {
		if b := w.byte(); b == '"' || b == '\\' {
			w.i-- // broken, and who reads it says so
			return false
		} else if b|0x20 != want|0x20 {
			return false
		}
	}
	return true
}

func (w *weigher) value(b byte, s *shape) {
	if s == nil {
		s = &shape{}
	}
	if w.deep++; w.deep > 10000 {
		panic(trouble{errors.New("it is nested too deep")})
	}
	defer func() { w.deep-- }()
	if b != 'n' {
		w.owed += s.more
	}
	switch b {
	case '"':
		w.text(false)
	case '[':
		for {
			switch b := w.next(); b {
			case ']':
				return
			case ',':
			default:
				w.owed += s.each
				w.value(b, s.in)
			}
		}
	case '{':
		for {
			switch w.next() {
			case '}':
				return
			case '"':
				in := s.in
				if key := w.text(s.fields != nil); s.fields != nil {
					in = s.field(key)
				}
				w.owed += s.each
				if w.next() == ':' {
					w.value(w.next(), in)
				}
			}
		}
	default:
		for strings.IndexByte(",]} \n\t\r", w.byte()) < 0 {
		}
		w.i--
	}
}
