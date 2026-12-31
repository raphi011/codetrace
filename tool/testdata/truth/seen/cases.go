package seen

type Box struct{ N, M int }
type Arr struct{ A [2]int }

func G1() int { b := &Box{N: S0}; gmut(b); return b.N }
func G2() int { b := &Box{N: S0}; b.Gmut(); return b.N }
func G3() int { b := Box{N: S0}; b.Gmut(); return b.N }
func G5() int { l := []int{S0, S1}; gswap(l); return l[0] }
func G6() int {
	a := &Arr{[2]int{S0, S2}}
	garr(a)
	r := 0
	for _, v := range a.A {
		r |= v
	}
	return r
}
func G4() int  { return S0 }
func G7() int  { b := &Box{N: S0}; gkeep(b); gpoke(); return b.N }
func G8() int  { b := &Box{N: S0}; ginc(&b.N); return b.N }
func G9() int  { x := S0; ginc(&x); return x }
func G10() int { b := &Box{N: S0}; gfor(b); return b.N }
