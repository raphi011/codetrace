package edge

import "testing"

func TestEdge(t *testing.T) {
	Swallow()
	Recover()
	Login("s3cret-arg", &User{"a", "s3cret-field"})
	Lined()
	for i := range 3 {
		Else(i)
	}
}

func TestLeft(t *testing.T) { Leave() }

func TestSlow(t *testing.T) {
	Login("s3cret-arg", &User{})
	Slow()
}
