package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// desk is a machine that has only these programs.
func desk(goos string, programs ...string) (machine, *[]string) {
	var ran []string
	m := machine{os: goos, env: func(string) string { return "" }, start: func(c []string) error { ran = c; return nil }}
	m.look = func(p string) (string, error) {
		if filepath.IsAbs(p) || slices.Contains(programs, p) {
			return filepath.Join("/bin", filepath.Base(p)), nil
		}
		return "", os.ErrNotExist
	}
	return m, &ran
}

// Every editor gets the exact place, and a path with anything in it as one argument.
func TestOpenIn(t *testing.T) {
	root := filepath.Join(t.TempDir(), "a b;$(touch x)'\"{line}")
	must(os.MkdirAll(root, 0o755))
	name := "-rf & it's.go"
	must(os.WriteFile(filepath.Join(root, name), []byte("a\nb\n\tc\n"), 0o600))
	tr, p := &Trace{Root: root, Files: map[string]string{name: "a\nb\n\tc\n"}}, filepath.Join(root, name)
	at, call := p+":3:2", "+call cursor(3,2)"
	for id, want := range map[string][]string{
		"code": {"/bin/code", "--goto", at}, "codium": {"/bin/codium", "--goto", at}, "cursor": {"/bin/cursor", "--goto", at}, "windsurf": {"/bin/windsurf", "--goto", at},
		"zed": {"/bin/zed", at}, "idea": {"/bin/idea", "--line", "3", "--column", "1", p}, "goland": {"/bin/goland", "--line", "3", "--column", "1", p},
		"hx": {"/bin/foot", "/bin/hx", at}, "nvim": {"/bin/foot", "/bin/nvim", call, "--", p}, "vim": {"/bin/foot", "/bin/vim", call, "--", p},
		"emacs": {"/bin/foot", "/bin/emacs", "-nw", "+3:2", p}, "kak": {"/bin/foot", "/bin/kak", "+3:2", p}, "micro": {"/bin/foot", "/bin/micro", "+3:2", p}, "nano": {"/bin/foot", "/bin/nano", "+3,2", p},
	} {
		m, ran := desk("linux", id, "foot")
		if err := m.openIn(tr, id, name, 3, 2, false); err != nil || !slices.Equal(*ran, want) {
			t.Errorf("%s: %v\n got %q\nwant %q", id, err, *ran, want)
		}
	}
}

// What can't be opened is said, and nothing is started.
func TestOpenInRefuses(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"same.go", "new.go", "line\nbreak.go"} {
		must(os.WriteFile(filepath.Join(root, f), []byte("x\n"), 0o600))
	}
	tr := &Trace{Root: root, Files: map[string]string{"same.go": "x\n", "new.go": "y\n", "gone.go": "x\n", "line\nbreak.go": "x\n", "../up.go": "x\n"}}
	for _, x := range []struct {
		id, file string
		line     int
		want     string
	}{
		{"code", "new.go", 1, "has changed since it was recorded"}, {"code", "gone.go", 1, "isn't there any more"}, {"code", "/etc/passwd", 1, "isn't a file of this trace"}, {"code", "../up.go", 1, "isn't a file of this trace"},
		{"code", "same.go", 9, "has no line 9"}, {"code", "same.go", 0, "has no line 0"}, {"code", "line\nbreak.go", 1, "control characters"},
		{"zed", "same.go", 1, "no editor"}, {"sh", "same.go", 1, "no editor"}, {"hx", "same.go", 1, "no terminal"},
	} {
		m, ran := desk("linux", "code", "hx")
		if err := m.openIn(tr, x.id, x.file, x.line, 1, false); err == nil || !strings.Contains(err.Error(), x.want) || *ran != nil {
			t.Errorf("%s %q:%d: %v, ran %q", x.id, x.file, x.line, err, *ran)
		}
	}
	m, ran := desk("linux", "code")
	if err := m.openIn(tr, "code", "new.go", 1, 1, false); !errors.Is(err, errMoved) {
		t.Error("a caller can't tell that the file has changed:", err)
	}
	if err := m.openIn(tr, "code", "new.go", 1, 0, true); err != nil || (*ran)[2] != filepath.Join(root, "new.go")+":1:1" {
		t.Error("anyway:", err, *ran)
	}
}

func TestTerminal(t *testing.T) {
	for _, x := range []struct {
		own  string
		has  []string
		want string
	}{
		{"kitty", []string{"kitty", "xdg-terminal-exec"}, "[/bin/xdg-terminal-exec]"}, {"kitty", []string{"foot", "kitty"}, "[/bin/kitty]"}, {"mine", []string{"mine", "foot"}, "[/bin/mine -e]"},
		{"gone", []string{"wezterm"}, "[/bin/wezterm start --]"}, {"", []string{"xterm", "konsole"}, "[/bin/konsole -e]"}, {"", nil, "[]"},
	} {
		m, _ := desk("linux", x.has...)
		m.env = func(k string) string { return map[string]string{"TERMINAL": x.own}[k] }
		if got, err := m.terminal(); fmt.Sprint(got) != x.want || (err == nil) != (got != nil) {
			t.Errorf("%q with %q: %v %v, want %s", x.own, x.has, got, err, x.want)
		}
	}
	m, _ := desk("darwin")
	if got, err := m.terminal(); err != nil || got[0] != "/usr/bin/osascript" || got[len(got)-1] != "--" || !slices.Contains(got, `set c to c & " " & quoted form of (a as text)`) {
		t.Error(got, err)
	}
}

// Editors are found by their program, their desktop file or their app. A link needs a program that takes it.
func TestOpeners(t *testing.T) {
	say := func(m machine) string {
		var out []string
		for _, o := range m.openers() {
			out = append(out, fmt.Sprint(o.ID, " ", o.URL, " ", o.Term, " ", o.Args))
		}
		return strings.Join(out, "\n")
	}
	data := t.TempDir()
	for f, s := range map[string]string{
		"code-url-handler.desktop":        "[Desktop Entry]\nExec=/opt/code/bin/code --open-url %U\nMimeType=x-scheme-handler/vscode;\n[Desktop Action x]\nMimeType=x-scheme-handler/cursor;\n",
		"jetbrains-goland-1a2b.desktop":   "[Desktop Entry]\nExec=\"/home/me/My \\\\\"Apps\\\\\"/goland\" %u\n",
		"com.vscodium.codium.desktop":     "[Desktop Entry]\nExec=/usr/bin/flatpak run --command=codium --file-forwarding com.vscodium.codium @@ %F @@\n",
		"something-else-entirely.desktop": "nothing",
	} {
		must(os.WriteFile(filepath.Join(data, f), []byte(strings.ReplaceAll(s, "\\\\", "\\")), 0o600))
	}
	m, _ := desk("linux", "code", "cursor", "nvim")
	m.look = func(p string) (string, error) {
		if filepath.IsAbs(p) {
			return p, nil
		}
		if slices.Contains([]string{"code", "cursor", "nvim"}, p) {
			return "/bin/" + p, nil
		}
		return "", os.ErrNotExist
	}
	m.data = []string{data}
	want := `code vscode://file false [code --goto {file}:{line}:{col}]
codium  false [/usr/bin/flatpak run --command=codium --file-forwarding com.vscodium.codium --goto {file}:{line}:{col}]
cursor  false [cursor --goto {file}:{line}:{col}]
goland  false [/home/me/My "Apps"/goland --line {line} --column {col0} {file}]
nvim  true [nvim +call cursor({line},{col}) -- {file}]`
	if got := say(m); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	mac, _ := desk("darwin")
	mac.apps = []string{t.TempDir()}
	app := filepath.Join(mac.apps[0], "Zed.app/Contents/MacOS/cli")
	must(os.MkdirAll(filepath.Dir(app), 0o755))
	must(os.WriteFile(app, nil, 0o755))
	if got, want := say(mac), "zed zed://file false ["+app+" {file}:{line}:{col}]"; got != want {
		t.Errorf("macOS: got %s, want %s", got, want)
	}
	ids := map[string]bool{}
	for _, e := range editors {
		if ids[e.id] {
			t.Error("twice:", e.id)
		}
		ids[e.id] = true
	}
}
