package least

func note() {}

func add(p *int, n int) int {
	*p += n
	note()
	return *p
}
func Add() int { x := S0; return add(&x, S1) }

func save(l []int) int {
	old := &Box{}
	old.N = l[0]
	l[0] = S1
	note()
	return old.N
}
func save2(l, m []int) int {
	m[0] = l[0]
	l[0] = S1
	note()
	return m[0]
}
func Save() int  { return save([]int{S0}) }
func Save2() int { return save2([]int{S0}, []int{S2}) }

type Box struct{ N int }

func Count() int {
	m := map[string]int{"a": S0}
	m["a"] |= S1
	return m["a"]
}
