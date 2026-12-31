package main

import (
	"fmt"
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
	fewObjects(t, 3, func() *Trace { return tr("reuse") })
	fewObjects(t, 2, func() *Trace { return tr("life") })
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
	if os := tr("slim").objectsOf("Slim"); len(os) != 0 {
		t.Errorf("nothing can tell when an object with these slots is gone, so it has no history: %v", os)
	}
}

func TestHistoryJava(t *testing.T) {
	if apartJVM(t, "mvn") {
		return
	}
	dir := jvmProject(t, "jvm-java", "mvn")
	checkThings(t, func(name string) *Trace { return recorded(t, "-dir", dir, "-run", "ThingsTest."+name) }, "Item", "status", "total")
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
