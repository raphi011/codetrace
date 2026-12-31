package calls

func callsAcc(note func(string, int)) {
	for _, s := range []*Acc{NewAcc(), {b: &Box{N: S50}, m: map[string]int{"b": S51}, l: []int{S52, S53}}} {
		note("Acc.GetN", s.GetN())
		s.PutN()
		note("Acc.GetN", s.GetN())
		note("Acc.Swap", s.Swap())
		note("Acc.GetN", s.GetN())
		s.n = S54
		note("Acc.GetN", s.GetN())
		note("Acc.Local", s.Local())
		note("Acc.GetB", s.GetB())
		s.PutB()
		note("Acc.GetB", s.GetB())
		note("Acc.GetM", s.GetM())
		note("Acc.Get", s.Get("a"))
		s.PutM("a")
		s.PutM("c")
		note("Acc.Get", s.Get("a"))
		note("Acc.Get", s.Get("b"))
		note("Acc.GetL", s.GetL(1))
		s.PutL()
		note("Acc.GetL", s.GetL(2))
		s.SetL(1)
		note("Acc.GetL", s.GetL(1))
		note("Acc.GetL", s.GetL(0))
		note("Acc.Sum", s.Sum())
		s.PutA(0)
		note("Acc.GetA", s.GetA(0))
		note("Acc.GetA", s.GetA(1))
		s.PutIn()
		note("GetBox", GetBox(&s.In))
		SetInt(&s.In.N)
		note("GetBox", GetBox(&s.In))
		b := &Box{N: S55}
		s.Keep(b)
		SetBox(b)
		note("Acc.GetB", s.GetB())
		b.N = S56
		note("Acc.GetB", s.GetB())
		t := NewAcc()
		t.PutN()
		s.Link(t)
		note("Acc.Next", s.Next())
		*t = Acc{n: S57}
		note("Acc.Next", s.Next())
	}
	v := Plain()
	note("Acc.GetN", v.GetN())
	v.PutN()
	w := v
	v.Swap()
	note("Acc.GetN", w.GetN())
}

func callsParts(note func(string, int)) {
	b := &Box{}
	note("PartN", PartN(&b.N, b))
	note("PartOf", PartOf(&b.N, b))
	l := []int{S50, S51}
	note("PartL", PartL(&l[0], l))
	o := &struct{ B Box }{}
	note("PartN", PartN(&o.B.N, &o.B))
}

func callsPlaces(note func(string, int)) {
	n := S58
	SetInt(&n)
	note("GetInt", GetInt(&n))
	l := []int{S50, S51}
	SetAt(l, 0)
	note("GetAt", GetAt(l))
	note("GetAt", GetAt(l[1:]))
	SetAt(l[1:], 0)
	note("GetAt", GetAt(l[1:]))
	m := MakeList()
	note("GetAt", GetAt(m))
	k := map[string]int{}
	SetIn(k)
	note("GetIn", GetIn(k))
	k["a"] = S52
	note("GetIn", GetIn(k))
	l[0] = m[1]
	note("GetAt", GetAt(l))
	f := Later()
	note("Shared", Shared())
	f()
	note("Shared", Shared())
	note("GetBox", GetBox(shared))
	note("Hidden", Hidden())
	set, get := Closed()
	note("Closed.func2", get())
	set()
	note("Closed.func2", get())
	c := make(chan *Box, 1)
	Send(c)
	note("GetBox", GetBox(<-c))
	b := &Box{}
	SetBox(b)
	Fill(b)
	note("GetBox", GetBox(b))
	Via(b)
	note("Box.Get", b.Get())
	Via(Wrap{b})
	note("GetBox", GetBox(b))
	g := &List[int]{}
	AddTo(g)
	g.Add(S53)
	note("First", First(g))
	func() {
		defer func() { note("GetBox", GetBox(recover().(*Box))) }()
		Throw()
	}()
	Fail(b)
	note("GetBox", GetBox(b))
	for b := range Keyed() {
		note("GetBox", GetBox(b))
	}
}

func callsPool(note func(string, int)) {
	Give()
	note("Take", Take())
}
