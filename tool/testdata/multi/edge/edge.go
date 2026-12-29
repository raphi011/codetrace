// Package edge is below its go.mod, and has a panic that fmt catches, secrets and //line.
package edge

import (
	"fmt"
	"os"
	"time"
)

type T struct{ p *int }

func (t T) String() string { return fmt.Sprint(*t.p) }

func Swallow() int {
	n := 0
	for i := 0; i < 1; i++ {
		s := fmt.Sprintf("%v", T{})
		n = len(s)
		n++
	}
	return n
}

func Recover() (n int) {
	defer func() { recover() }()
	n = 1
	fail()
	n = 2
	return n
}

func fail() { panic("no") }

type User struct{ Name, Token string }

func Login(token string, u *User) (pin string) {
	u.Token = "s3cret-var"
	m := map[string]string{"token": "s3cret-map"}
	return m["token"]
}

func Slow() {
	os.WriteFile(os.Getenv("STARTED"), nil, 0o600)
	time.Sleep(time.Minute)
}
