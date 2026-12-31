package origins

import "testing"

type both struct{ in doer }

func (b both) Do(n int) int {
	b.in.Do(n)
	return n + 1
}

type holder struct{ b *Box }

func (h *holder) Keep(b *Box) { h.b = b }
func (h *holder) Poke()       { h.b.N++ }

func TestMore(t *testing.T) {
	Bumpy(5)
	Embedded()
	Cast(11, 12)
	CastNot(11)
	Skipped(false)
	Letters()
	Middle(11, 12, 13)
	Held(11, 12)
	Jump(3)
	Promoted(11, 12)
	PromotedPtr(11, 12)
	Value(11, 12)
	Methods(11, 12, 13)
	Tally([]string{"a", "b", "a"})
	Deleted(11)
	Cleared(11)
	Copied(11, 12)
	Errs("x", "17")
	SameLine(11, 12)
	Sort([]Box{{N: 12}, {N: 11}})
	SortKeys(map[string]int{"b": 1, "a": 2})
	Recovered(11, 12)
	Nested(11, 15)
	NestedPtr(11, 15)
	RangeCopy(11, 12)
	Iface(11, 12)
	Switch(11)
	Switch(&Box{N: 12})
	Stores(11, 15)
	Loopy(3)
	b := &Box{N: 1, Next: &Box{N: 2}}
	Walk(b)
	b.Next.N = 7
	Walk(b)
	Method(11, 12)
	DeferArg(11, 12)
	DeferLoop(11)
	Redeclared(11)
	Compound(11, 15)
	Interleaved(11)
	Recur(&Box{}, 2)
	Local(2)
	SwapFields(11, 12)
	AddrField(11, 12)
	Cond(15, 12)
	Min(11, 12)
	LenOf([]int{1, 2})
	Late(11)
	Appended(11, 12)
	Break([]int{4, 5, 6}, 5)
	Two(11, 12)
	Assert(11)
	Assert("no")
	AssertCall(11)
	Again(11, 12)
	Counted(2)
	Wrapped(both{real{}}, 11)
	Kept(&holder{}, 11)
	Many(1100)
	SignUp("Ada", "made-up-word")
	Literal(11, 12)
	OneLiner(11, 12)
	Inner(11, 12)
	Outer2(11, 12)
	PtrPtr(11, 12)
	Struct(11, 12)
	b2, set := Hold()
	Use(b2, set, 11)
	Seen(11, 12)
	Keys(11, 12)
	Runes(11, 12)
	Any(11, 12)
	Same2(11, 12)
	Filled(11)
	Heads(11, 5)
	HeadCount(2)
}
