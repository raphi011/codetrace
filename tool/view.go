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
		file, id, _ := strings.Cut(path, "#")
		if out = strings.TrimSuffix(file, ".json"); id != "" {
			out += "-" + strings.ReplaceAll(id, "/", "-")
		}
		out += ".html"
	}
	writePage(t.Title, t, editing(here(), t), out, quiet)
}

func writePage(title string, data any, edit *Editing, out string, quiet bool) {
	page, err := pageFrom(viewer, title, data, edit)
	must(err)
	must(os.WriteFile(out, []byte(page), 0o600))
	abs, _ := filepath.Abs(out)
	fmt.Println("wrote", abs)
	if !quiet && browse(abs) != nil {
		fmt.Println("open it in your browser")
	}
}

// pageFrom puts a trace or a review into the viewer, and what it takes to open their files.
func pageFrom(viewer, title string, data any, edit *Editing) (string, error) {
	b, err := packed(data, edit)
	if err != nil {
		return "", err
	}
	e, err := json.Marshal(edit) // escapes <, > and &, so it can't end the script tag
	if err != nil {
		return "", err
	}
	page := viewer
	for _, x := range [][2]string{
		{"<title>%TITLE%", "<title>" + strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(title)},
		{`id="trace">%TRACE%`, `id="trace">` + b},
		{`id="editors">%EDITORS%`, `id="editors">` + string(e)},
	} {
		before, after, ok := strings.Cut(page, x[0])
		if !ok {
			return "", fmt.Errorf("the built-in viewer is damaged: %s", x[0])
		}
		page = before + x[1] + after
	}
	return page, nil
}

// browse opens a file in the reader's browser.
func browse(file string) error {
	cmd := map[string][]string{"darwin": {"open"}, "windows": {"rundll32", "url.dll,FileProtocolHandler"}}[runtime.GOOS]
	if cmd == nil {
		cmd = []string{"xdg-open"}
	}
	return exec.Command(cmd[0], append(cmd[1:], file)...).Start()
}
