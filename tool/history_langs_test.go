package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The other languages say between which places an object changed, and never which line did it.
func checkThings(t *testing.T, tr func(name string) *Trace, typ, status, total string) {
	t.Helper()
	of := func(name string) []*Object {
		t.Helper()
		x := tr(name)
		if x.Objects == nil {
			t.Fatal("it doesn't tell objects apart")
		}
		if x.Objects.Full != 0 {
			t.Errorf("%s: %d objects are too many", name, x.Objects.Full)
		}
		has(t, page(t, x, "objects"), "==")
		return x.objectsOf(typ)
	}
	// Constructors and variables also show an object, so only what is passed and changes counts here.
	told := func(o *Object) (s []string) {
		for _, x := range o.story() {
			if strings.HasPrefix(x, "changed") || strings.HasPrefix(x, "set") || strings.HasPrefix(x, "passed") {
				s = append(s, x)
			}
		}
		return
	}
	paid := fmt.Sprintf(`changed %s "new" -> "paid"`, status)
	life := of("life")
	if len(life) != 2 {
		t.Fatalf("%d objects, want two that are equal", len(life))
	}
	a := strings.Join(told(life[0]), "\n")
	if strings.Count(a, paid) != 1 || strings.Count(a, "passed in") < 4 || strings.Count(a, "changed") != 2 { // the other one is in its list now
		t.Errorf("the first one:\n%s", a)
	}
	if b := strings.Join(told(life[1]), "\n"); strings.Contains(b, "changed") || strings.Count(b, "passed in") < 2 {
		t.Errorf("the other one, which nobody changed:\n%s", b)
	}

	x, n := tr("finals"), 0
	for _, o := range x.objectsOf(typ) {
		for _, e := range o.Entries {
			if e.Field != status {
				continue
			}
			// The finally is in the call. That something changed it after the call would be wrong.
			if n++; e.From.How == "out" {
				t.Errorf("it changed in the call, not from %s to %s", x.where(*e.From), x.where(e.ObjectAt))
			}
		}
	}
	if n != 1 {
		t.Errorf("a finally changed the result once, not %d times", n)
	}

	many := of("reuse")
	if len(many) != 200 {
		t.Errorf("%d objects, want 200: one that is gone isn't the next one at its address", len(many))
	}
	for i, o := range many {
		if s := strings.Join(told(o), "\n"); strings.Count(s, "changed") != 1 || !strings.Contains(s, fmt.Sprintf("changed %s 0 -> %d", total, i+1)) {
			t.Fatalf("one of many:\n%s", s)
		}
	}

	was, sure := 0, 0
	for _, e := range of("together")[0].Entries {
		if e.Field != total || e.Mixed {
			continue
		}
		var a, b int
		fmt.Sscan(e.Old, &a)
		fmt.Sscan(e.New, &b)
		if sure++; b <= a || b < was {
			t.Errorf("it went from %d to %d, after %d, and nothing says that this is unknown", a, b, was)
		}
		was = b
	}
	if sure == 0 {
		t.Error("nothing is known of what threads did one after another")
	}
	checkEqual(t, tr("equal"), typ)
	x = tr("shadow")
	c := x.objectsOf("Child")
	if len(c) != 1 || c[0].Blind != nil || c[0].changes() != 1 || !strings.Contains(strings.Join(told(c[0]), "\n"), `ame "a" -> "b"`) {
		t.Errorf("two fields with one name: %s", jsonText(c))
	}
	fewObjects(t, 3, func() *Trace { return tr("reuse") })
	fewObjects(t, 2, func() *Trace { return tr("life") })
}

// checkEqual checks that a value is as long as it would be without the numbers of its objects, and that those are there.
func checkEqual(t *testing.T, x *Trace, typ string) {
	t.Helper()
	var got []string
	for i, n := range x.Nodes {
		if s := strings.ToLower(x.name(i)); strings.HasSuffix(s, ".open") || strings.HasSuffix(s, ".open_") {
			got = append(got, tidy(n.In[0]))
		}
	}
	part := func(n int) string { return fmt.Sprintf(`{name: "a part like any other", n: %d}`, n) }
	all := func(parts, state string) string { return fmt.Sprintf(`{parts: [%s], state: "%s"}`, parts, state) }
	if typ == "Order" { // Python
		part = func(n int) string { return fmt.Sprintf(`{n: %d}`, n) }
	}
	if x.Lang.ID == "csharp" { // what is short comes first
		part = func(n int) string { return fmt.Sprintf(`{Name: "a part like any other", N: %d}`, n) }
		all = func(parts, state string) string { return fmt.Sprintf(`{State: "%s", Parts: [%s]}`, state, parts) }
	}
	many := fmt.Sprintf("%s ×30, %s, %s ×69", part(1), part(2), part(1))
	want := []string{all(part(1)+" ×100", "new"), all(many, "new"), all(many, "shut")}
	same(t, "as long as without numbers", got, want...)
	boxes := x.objectsOf("Box")
	if len(boxes) != 1 {
		t.Fatalf("%d boxes", len(boxes))
	}
	n := 0
	for _, e := range boxes[0].Entries {
		if e.tells() && e.Old != "[]" { // it was filled before
			if n++; !strings.EqualFold(e.Field, "state") {
				t.Errorf("only its state changed: %+v", e)
			}
		}
	}
	parts := x.objectsOf("Part")
	if n != 1 || boxes[0].Blind != nil || len(parts)+x.Objects.More < 100 {
		t.Errorf("%d changes, blind %v, %d parts and %d more", n, boxes[0].Blind, len(parts), x.Objects.More)
	}
	n = 0
	for _, o := range parts {
		if n += o.changes(); o.changes() > 0 && !strings.Contains(strings.ToLower(strings.Join(o.story(), "\n")), "changed n 1 -> 2") {
			t.Errorf("a part: %v", o.story())
		}
	}
	if n != 1 {
		t.Errorf("%d parts changed, want one", n)
	}
}

// checkEnds checks that what is seen in a finalizer isn't taken for a new object.
func checkEnds(t *testing.T, x *Trace) {
	t.Helper()
	if os := x.objectsOf("Last"); len(os) != 0 {
		t.Errorf("nobody can tell which one it is: %+v", os)
	}
	if n := len(x.objectsOf("Part")) + x.Objects.More; n != 1 {
		t.Errorf("%d objects in it, want one", n)
	}
	if !slices.ContainsFunc(x.Nodes, func(n Node) bool { return strings.HasSuffix(x.Fns[n.Fn].Name, "close") }) {
		t.Error("no finalizer was recorded")
	}
}

// fewObjects records a test with more objects than get a number.
func fewObjects(t *testing.T, most int, tr func() *Trace) {
	t.Helper()
	objectLimit = most
	defer func() { objectLimit = 0 }()
	x := tr()
	n := len(x.Objects.List) + x.Objects.More
	if most == 3 && x.Objects.Full == 0 && n > 100 && x.Lang.ID == "python" { // each is gone before the next one, so there is room
		return
	}
	if n != most || x.Objects.Full != most { // one that came later and has a number may have been seen without
		t.Errorf("%d objects have a number, want %d, and it says that there were too many after %d", n, most, x.Objects.Full)
	}
	says := fmt.Sprintf("The recorder stopped numbering objects after %d. Those that came later have no history, and nothing counts them", most)
	has(t, printed(t, func() { x.listObjects("", false) }), says)
	has(t, page(t, x, "objects"), says)
}

func TestHistoryPython(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-traps", false)
	tr := func(name string) *Trace { return recorded(t, "-dir", dir, "-run", "ThingsTest.test_thing_"+name) }
	checkThings(t, tr, "Order", "status", "total")
	o := tr("comes").objectsOf("Order")
	var fields []string
	for _, e := range o[0].story() {
		if strings.HasPrefix(e, "changed") {
			fields = append(fields, e)
		}
	}
	same(t, "attributes that come and go", fields, `changed paid_at  -> "noon"`, `changed paid_at "noon" -> `)
	checkEnds(t, tr("ends"))
	o = tr("clash").objectsOf(".Bare")
	fields = nil
	for _, e := range o[0].story() {
		if strings.HasPrefix(e, "changed") {
			fields = append(fields, e)
		}
	}
	same(t, "a field with the name of a type", fields, "changed set  -> [1]", "changed set [1] -> [1, 2]", "changed x  -> 1")
	c := tr("clash").objectsOf(".Holder")
	if len(o) != 1 || len(c) != 1 || c[0].changes() != 0 {
		t.Errorf("what it is in didn't change: %+v", c)
	}
	o = tr("odd").objectsOf(".an_odd_name_")
	if len(o) != 1 || o[0].changes() == 0 {
		t.Errorf("a type with an odd name: %+v", o)
	}
	if os := tr("slim").objectsOf("Slim"); len(os) != 0 {
		t.Errorf("nothing can tell when an object with these slots is gone, so it has no history: %v", os)
	}
}

func TestHistoryJava(t *testing.T) {
	if apartJVM(t, "mvn") {
		return
	}
	dir := jvmProject(t, "jvm-java", "mvn")
	tr := func(name string) *Trace { return recorded(t, "-dir", dir, "-run", "ThingsTest."+name) }
	checkThings(t, tr, "Item", "status", "total")
	checkEnds(t, tr("ends"))
}

// Kotlin lets a name have blanks and brackets, and the classes in a test have its name.
func TestHistoryKotlin(t *testing.T) {
	if apartJVM(t, "gradle") {
		return
	}
	dir := jvmProject(t, "jvm-kotlin", "gradle")
	for _, name := range []string{"pays (an order), and more", "rejects (an order", "it's 1) paid - or not"} {
		x := recorded(t, "-dir", dir, "-pkg", ":core", "-run", "ThingsTest."+name)
		for typ, field := range map[string]string{"Fake": "paid", "Till": "sum"} {
			o := x.objectsOf(typ)
			if len(o) != 1 || !slices.Contains(o[0].story(), fmt.Sprintf("changed %s 0 -> 3", field)) {
				t.Errorf("%s: %s: %+v", name, typ, o)
			}
		}
		for i := range x.Nodes {
			for _, v := range x.Nodes[i].In {
				if s := tidy(v); strings.Contains(s, "paid: 3") && s != "[{paid: 3}, {gate: {paid: 3}, sum: 3}]" && s != "{paid: 3}" {
					t.Errorf("%s: %s is %s", name, v, s)
				}
			}
		}
	}
}

func TestHistoryCSharp(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	dir := csharpProject(t)
	tr := func(name string) *Trace {
		return recorded(t, "-dir", dir, "-pkg", "Traps", "-run", "ThingsTest."+strings.ToUpper(name[:1])+name[1:])
	}
	checkThings(t, tr, "Item", "Status", "Total")
	c := tr("generic").objectsOf("[]>")
	if len(c) != 1 || !slices.Contains(c[0].story(), "changed N 0 -> 2") {
		t.Errorf("a type with brackets in its name: %+v", c)
	}
	x := tr("structs")
	for _, o := range x.Objects.List {
		if strings.HasSuffix(o.Type, "Point") || strings.HasSuffix(o.Type, "Pair") {
			t.Errorf("a struct is a copy each time, so it has no history: %+v", o)
		}
	}
	if os := x.objectsOf("Item"); len(os) != 1 || !strings.Contains(strings.Join(os[0].story(), "\n"), `changed Status "new" -> "in a struct"`) {
		t.Errorf("what is in a struct: %v", os)
	}
}
