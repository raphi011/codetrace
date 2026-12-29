package main

import (
	"encoding/json"
	"os"
	"testing"
)

// Go and the page take values apart in the same way: both are held against testdata/values.json.
func TestValues(t *testing.T) {
	b, err := os.ReadFile("testdata/values.json")
	must(err)
	var cases []struct {
		V, Tidy, Cut string // cut to 4 characters
		Dull         bool
		Parts        map[string]string
	}
	must(json.Unmarshal(b, &cases))
	for _, c := range cases {
		x := tidy(c.V)
		if x != c.Tidy || dull(x) != c.Dull {
			t.Errorf("%s is %s, says nothing %v", c.V, x, dull(x))
		}
		if s := cut(x, 4); c.Cut != "" && s != c.Cut {
			t.Errorf("%s is cut to %s", x, s)
		}
		for path, want := range c.Parts {
			if got, ok := field(x, path); !ok || got != want {
				t.Errorf("%s%s is %s, %v", x, path, got, ok)
			}
		}
	}
	if s := pageOf(t, json.RawMessage(b), nil, "values"); s != "" {
		t.Error(s)
	}
}
