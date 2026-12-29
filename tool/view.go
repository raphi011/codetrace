package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// The page is built from viewer/src and checked in, so that go install needs no Node.
//
//go:generate pnpm --dir viewer install --frozen-lockfile
//go:generate pnpm --dir viewer build
//go:embed viewer/dist/index.html
var viewer string

// view writes one self-contained page. It loads nothing from the network, so the trace stays on this machine.
func view(args []string) {
	out, quiet := "", false
	t, path, _ := open("view", args, func(f *flag.FlagSet) {
		f.StringVar(&out, "o", "", "page to write (default: next to the trace)")
		f.BoolVar(&quiet, "no-open", false, "only write the page")
	})
	if out == "" {
		out = strings.TrimSuffix(path, ".json") + ".html"
	}
	b, err := json.Marshal(t) // escapes <, > and &, so it can't end the script tag
	must(err)
	page := viewer
	for _, x := range [][2]string{
		{"<title>%TITLE%", "<title>" + strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(t.Title)},
		{`id="trace">%TRACE%`, `id="trace">` + string(b)},
	} {
		before, after, ok := strings.Cut(page, x[0])
		if !ok {
			die("the built-in viewer is damaged: %s", x[0])
		}
		page = before + x[1] + after
	}
	must(os.WriteFile(out, []byte(page), 0o600))
	abs, _ := filepath.Abs(out)
	fmt.Println("wrote", abs)
	if quiet {
		return
	}
	cmd := map[string][]string{"darwin": {"open"}, "windows": {"rundll32", "url.dll,FileProtocolHandler"}}[runtime.GOOS]
	if cmd == nil {
		cmd = []string{"xdg-open"}
	}
	if err := exec.Command(cmd[0], append(cmd[1:], abs)...).Start(); err != nil {
		fmt.Println("open it in your browser")
	}
}
