// Package hush has functions whose names are to be redacted. What they give is made
// when the program starts, so that no source has it.
package hush

import (
	"errors"
	"fmt"
	"strings"
)

var base = strings.ToUpper("hunter")

type Store struct{ n int }

func Token() string { return base + "-plain" }

func (s *Store) NewToken() string {
	made := base + "-local"
	return strings.TrimSpace(made)
}

func (s *Store) Token() (out string, err error) {
	out = base + "-named"
	out += "!"
	defer func() { out += "-deferred" }()
	return
}

type Box[T any] struct{ v T }

func (b Box[T]) Token() []T { return []T{b.v} }

func TokenOf[T any](v T) *T { return &v }

func TokenMaker() func() string {
	return func() string {
		inner := base + "-closure"
		return inner
	}
}

func TokenPanic() {
	msg := base + "-panic"
	defer func() {
		if r := recover(); r != nil {
			panic(r)
		}
	}()
	panic(msg)
}

func TokenError() (string, error) { return "", errors.New(base + "-error") }

type source interface{ Token() (string, error) }

func pass() { TokenPanic() }

func caught() (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = true
		}
	}()
	pass()
	return false
}

// other panics with something that nobody hides.
func other() (s string) {
	defer func() {
		r := recover()
		s = fmt.Sprint(r)
	}()
	panic("seen")
}

func Use() int {
	a := Token()
	st := &Store{1}
	b := st.NewToken()
	var src source = st
	c, err := src.Token()
	var d = string([]byte(Token()))
	n := 0
	for _, x := range (Box[int]{7}).Token() {
		n += x
	}
	if e := *TokenOf(3); e == 3 {
		n++
	}
	f := TokenMaker()()
	_, err = TokenError()
	first := Token()[1:]
	if err != nil && caught() && other() == "seen" {
		n++
	}
	return n + len(a+b+c+d+f+first)
}
