package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed viewer
var assets embed.FS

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
	get := func(n string) string {
		b, err := assets.ReadFile("viewer/" + n)
		must(err)
		return string(b)
	}
	part := func(s, a, b string) string {
		_, s, ok := strings.Cut(s, a)
		s, _, ok2 := strings.Cut(s, b)
		if !ok || !ok2 {
			die("the built-in viewer is damaged: %s", a)
		}
		return s
	}
	design := get("Main.dc.html")
	_, logic, _ := strings.Cut(design, "data-dc-script")
	b, err := json.Marshal(t) // escapes <, > and &, so it can't end the script tag
	must(err)
	page := strings.NewReplacer(
		"%TITLE%", strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(t.Title),
		"%FONTS%", get("fonts.css"),
		"%STYLE%", part(design, "<style>", "</style>"),
		"%TEMPLATE%", part(design, "</helmet>", "</x-dc>"),
		"%PREACT%", get("preact.min.js"),
		"%LOGIC%", part(logic, ">", "</script>"),
		"%RUNTIME%", get("mini.js"),
		"%TRACE%", string(b),
	).Replace(get("page.html"))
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
