package hush

import "testing"

func TestHush(t *testing.T) {
	if Use() == 0 {
		t.Fatal("nothing")
	}
}

func TestHushFails(t *testing.T) {
	Use()
	t.Fatal(Token())
}

func TestHushDies(t *testing.T) { TokenPanic() }
