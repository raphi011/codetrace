//go:build go1.21

// The rounds of a loop share its variable, as they did before Go 1.22.
package shared

type Box struct{ N int }

func RangePtr() int {
	var ps []*int
	for _, v := range []int{S0, S1} {
		ps = append(ps, &v)
	}
	return *ps[0]
}
func RangeCap() int {
	var fs []func() int
	for _, v := range []int{S0, S1} {
		fs = append(fs, func() int { return v })
	}
	return fs[0]()
}
func RangeStruct() int {
	var ps []*Box
	for _, v := range []Box{{S0}, {S1}} {
		ps = append(ps, &v)
	}
	return ps[0].N
}
func RangeStruct2() int {
	m := map[string]*Box{}
	for i, v := range []Box{{S0}, {S1}} {
		m[[]string{"a", "b"}[i]] = &v
	}
	return m["a"].N
}
func fst(vs []int) (r int) {
	var f func() int
	for i, v := range vs {
		if i == 0 {
			f = func() int { return v }
		}
	}
	return f()
}
func RangeCap2() int { return fst([]int{S0, S1}) | fst([]int{S0, S2}) }
