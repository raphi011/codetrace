package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A module can say that it is of a Go that lacks what the recorder's own code uses.
func TestGoOldModule(t *testing.T) {
	if apart(t) {
		return
	}
	dir := smallModule(t, map[string]string{"add.go": "package old\n\nfunc Add(a, b int) int {\n\tif s := a + b; s > 0 {\n\t\treturn s\n\t}\n\treturn 0\n}\n",
		"add_test.go": "package old\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) { Add(1, 2) }\n"})
	for _, v := range []string{"1.17", "1.20"} {
		must(os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module old\n\ngo "+v+"\n"), 0o600))
		f := filepath.Join(t.TempDir(), "t.json")
		record([]string{"-dir", dir, "-run", "TestAdd", "-o", f})
		if tr, _, _ := open("test", []string{"-t", f}, nil); tr.Test != "passed" || len(tr.Nodes) == 0 {
			t.Error(v, tr.Test)
		}
	}
}
