// Package steps has heads that assign to what is there already, and loops whose step does.
package steps

type Box struct {
	N, M int
	L    []int
	Next *Box
}

func fresh() *Box                { return &Box{N: S0, M: S1, L: []int{S2, S3}, Next: &Box{N: S4, M: S5}} }
func (b *Box) jump(n int) bool   { b.N = n; return true }
func both(a, b int) (int, int)   { return b, a }
func give(n int) int             { return n }
func (b *Box) take() (int, bool) { return b.M, true }
func box(n int) *Box             { return &Box{N: n} }

func I1() int {
	b := fresh()
	if b.N = S10; b.jump(S11) {
		return b.N
	}
	return 0
}
func I2() int {
	b := fresh()
	x := 0
	if b.N = S10; b.N > 100 && x > 0 {
		return 0
	}
	return b.N
}
func I3() int {
	b, x := fresh(), 0
	if b.N, x = both(S10, S11); x > 0 && b.N == 0 {
		return x
	} else if b.M, x = both(S12, x); b.jump(S13) {
		return b.N | b.M | x
	}
	return 0
}
func I4() int {
	b := fresh()
	var ok bool
	if b.Next.N, ok = b.take(); !ok {
		return 0
	}
	return b.Next.N
}
func I5() int {
	x := S10
	if x := x | S11; x > 0 {
		x |= S12
	}
	if x |= S13; x > 0 {
		return x
	}
	return 0
}
func I6() int {
	b := fresh()
	if b.N |= S10; b.jump(b.N | S11) {
		return b.N
	}
	return 0
}
func W1() int {
	b := fresh()
	switch b.N = S10; b.jump(S11) {
	case true:
		return b.N
	}
	return 0
}
func W2() int {
	b, r := fresh(), 0
again:
	switch b.N, b.M = b.M, b.N; {
	case r == 0:
		r = b.N
		for range 2 {
			break again
		}
	}
	return r | b.M
}
func W3() int {
	b, r, n := fresh(), 0, 0
again: // a goto runs the head once more
	switch b.N |= b.M; {
	case n == 0:
		n++
		b.M = S10
		goto again
	default:
		r = b.N
	}
	return r
}
func W4() int {
	b := fresh()
	var v any = b
	switch b.N = S10; x := v.(type) {
	case *Box:
		return x.N
	}
	return 0
}
func F1() int {
	b, n := fresh(), 0
	for b.N = S10; n < 2; b.N = S11 {
		n++
	}
	return b.N
}
func F2() int {
	b, n := fresh(), 0
	for b.N = S10; n < 2; b.N = S11 {
		n++
		if b.N > 0 {
			break
		}
	}
	return b.N
}
func F3() int {
	x, y, r, n := S10, S11, 0, 0
	for ; n < 2; x, y = y, x {
		if n++; n == 2 {
			r = x
		}
	}
	return r
}
func F4() int {
	b, r := fresh(), 0
	for i := 0; i < 2; i, b.N = i+1, b.M {
		r = b.N
		b.M = S10
	}
	return r
}
func F5() int {
	b := fresh()
	for i, x := 0, S10; i < 3; i, x, b.N = i+1, b.N, x {
	}
	return b.N
}
func F6() int {
	r := 0
	b := fresh()
	for ; b != nil; b = b.Next {
		r |= b.N
	}
	return r
}
func F7() int {
	b, r, n := fresh(), 0, 0
outer:
	for b.N = S10; n < 3; b.N |= S11 {
		for range 2 {
			if n++; n == 1 {
				continue outer
			}
			if n == 3 {
				r = b.N
				break outer
			}
		}
		b.N = S12
	}
	return r
}
func F8() int {
	b, n := fresh(), 0
	for b.L[0] = S10; n < 1; b.L[1] = S11 {
		n++
	}
	return b.L[1]
}
func F9() int {
	b, r := fresh(), 0
	for b.N = give(S10); b.jump(b.N | S11); b.N = give(b.N | S12) {
		if r > 0 {
			return b.N
		}
		r = b.N
	}
	return 0
}
func F10() int {
	b, n := fresh(), 0
	for b.N = S10; ; b.N |= S11 {
		if n++; n == 2 {
			return b.N
		}
	}
}
func F11() int {
	r := 0
	for i := 0; i < 2; i++ {
		var x int
		for x = S10; i == 5; x = S11 {
		}
		r |= x
	}
	return r
}
func F12() int {
	b, n := fresh(), 0
	for ; n < 2; b = box(b.N | S10) {
		n++
	}
	return b.N
}
func F13() int {
	b, n := fresh(), 0
	for p := *b; n < 2; p.N = S10 {
		if n++; n == 2 {
			return p.N
		}
	}
	return 0
}
func F14() int {
	n, x := 0, S9
again: // the head runs again, and what that leads to with it
	for x := S10; n < 9; x = S11 {
		if n++; n == 2 {
			goto again
		} else if n == 3 {
			return x
		} else if n == 8 {
			break again
		}
	}
	return x
}
func F15() int {
	n, x := 0, S9
again:
	for x = S10; n < 9; x = S11 {
		if n++; n == 2 {
			goto again
		} else if n == 3 {
			return x
		}
	}
	return x
}
func F16() int {
	l, n := []int{S10, S11}, 0
	b := fresh()
	for b.N = l[0]; n < 2; b.N = l[1] {
		n++
		l[1] = S12
	}
	return b.N
}
func F17() (r int) {
	b := fresh()
	func() {
		defer func() { recover() }()
		var q *Box
		for b.N = S10; ; b.N, q.N = S11, S12 {
		}
	}()
	return b.N
}
func F18() int {
	b, n := fresh(), 0
	for ; n < 2 && b.jump(S10); b.N, b.M = b.M, b.N {
		n++
	}
	return b.N | b.M
}
func F19() int {
	n, r := 0, 0
	for x := S10; n < 2 && func() bool { x |= S11; return true }(); x |= S12 {
		n++
		r = x
	}
	return r
}

func leave(l []*Box, n int) { // the break comes before the step
	for ; n < 5; l[0].M = S10 {
		if n++; n == 4 {
			break
		}
	}
}
func F20() int {
	b := fresh()
	leave([]*Box{b, b}, 3)
	return b.M
}
func F21() int {
	b := fresh()
	leave([]*Box{b, b}, 4)
	return b.M
}
func F22() int {
	b, n := fresh(), 0
	for ; n < 3; b.L[0], b.L[1] = b.L[1], b.L[0] {
		if n++; n == 2 {
			return b.L[0]
		}
	}
	return 0
}
