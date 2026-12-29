package main

import (
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Editors that are installed on this machine, and how each opens a file at a line and a column.
//
// The page gets the list from openers and opens those with a scheme by a link. For the others it
// takes a process: openIn starts one, for a file that the trace has. Nothing here goes through a shell.

// Opener is an editor that was found here.
type Opener struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	URL  string   `json:"url,omitempty"`  // what a link starts with, if this machine has a program for it
	Term bool     `json:"term,omitempty"` // it runs in a terminal
	Args []string `json:"args"`           // the command, with {file}, {line} and {col}

	cmd  []string
	kind *editor
}

type editor struct {
	id, name string
	programs []string // in the order to look for them
	desktop  string   // names of its desktop files on Linux, if the program isn't in PATH
	app      string   // on macOS: the app, and the program in it
	scheme   string
	term     bool
	args     []string
}

// Lines and columns count from 1, except the columns of JetBrains.
var (
	vscode    = []string{"--goto", "{file}:{line}:{col}"}
	suffix    = []string{"{file}:{line}:{col}"}
	plus      = []string{"+{line}:{col}", "{file}"}
	jetbrains = []string{"--line", "{line}", "--column", "{col0}", "{file}"}
)

// The links of VS Code are in its documentation (configure/command-line), "Opening VS Code with URLs".
// VSCodium, Cursor and Windsurf are built from its source and only change the scheme. Zed reads
// zed://file/PATH:LINE:COLUMN in open_listener.rs. JetBrains documents no link that works without Toolbox.
var editors = []editor{
	{"code", "VS Code", []string{"code"}, "code.desktop com.visualstudio.code.desktop visual-studio-code.desktop code_code.desktop", "Visual Studio Code.app/Contents/Resources/app/bin/code", "vscode", false, vscode},
	{"codium", "VSCodium", []string{"codium", "vscodium"}, "codium.desktop vscodium.desktop com.vscodium.codium.desktop codium_codium.desktop", "VSCodium.app/Contents/Resources/app/bin/codium", "vscodium", false, vscode},
	{"cursor", "Cursor", []string{"cursor"}, "cursor.desktop", "Cursor.app/Contents/Resources/app/bin/cursor", "cursor", false, vscode},
	{"windsurf", "Windsurf", []string{"windsurf"}, "windsurf.desktop", "Windsurf.app/Contents/Resources/app/bin/windsurf", "windsurf", false, vscode},
	// The daemon of ZFS is called zed, too.
	{"zed", "Zed", []string{"zeditor", "zedit", "zed-editor", "zed"}, "dev.zed.Zed.desktop", "Zed.app/Contents/MacOS/cli", "zed", false, suffix},
	{"idea", "IntelliJ IDEA", []string{"idea", "intellij-idea-ultimate-edition", "idea-ultimate", "idea-community", "intellij-idea-ultimate", "intellij-idea-community"}, "jetbrains-idea*.desktop idea.desktop intellij-idea*.desktop com.jetbrains.IntelliJ-IDEA-*.desktop", "IntelliJ IDEA*.app/Contents/MacOS/idea", "", false, jetbrains},
	{"goland", "GoLand", []string{"goland"}, "jetbrains-goland*.desktop goland.desktop com.jetbrains.GoLand.desktop", "GoLand*.app/Contents/MacOS/goland", "", false, jetbrains},
	{"pycharm", "PyCharm", []string{"pycharm", "pycharm-professional", "pycharm-community"}, "jetbrains-pycharm*.desktop pycharm*.desktop com.jetbrains.PyCharm-*.desktop", "PyCharm*.app/Contents/MacOS/pycharm", "", false, jetbrains},
	{"webstorm", "WebStorm", []string{"webstorm"}, "jetbrains-webstorm*.desktop webstorm.desktop com.jetbrains.WebStorm.desktop", "WebStorm*.app/Contents/MacOS/webstorm", "", false, jetbrains},
	{"rustrover", "RustRover", []string{"rustrover"}, "jetbrains-rustrover*.desktop rustrover.desktop com.jetbrains.RustRover.desktop", "RustRover*.app/Contents/MacOS/rustrover", "", false, jetbrains},
	{"studio", "Android Studio", []string{"android-studio", "studio"}, "android-studio.desktop jetbrains-studio*.desktop com.google.AndroidStudio.desktop", "Android Studio*.app/Contents/MacOS/studio", "", false, jetbrains},
	{"hx", "Helix", []string{"hx", "helix"}, "", "", "", true, suffix},
	{"nvim", "Neovim", []string{"nvim"}, "", "", "", true, []string{"+call cursor({line},{col})", "--", "{file}"}},
	{"vim", "Vim", []string{"vim"}, "", "", "", true, []string{"+call cursor({line},{col})", "--", "{file}"}},
	{"emacs", "Emacs", []string{"emacs"}, "", "", "", true, append([]string{"-nw"}, plus...)},
	{"kak", "Kakoune", []string{"kak"}, "", "", "", true, plus},
	{"micro", "Micro", []string{"micro"}, "", "", "", true, plus},
	{"nano", "nano", []string{"nano"}, "", "", "", true, []string{"+{line},{col}", "{file}"}},
}

// machine is what is looked at to find programs, so that the tests can bring their own.
type machine struct {
	os    string
	look  func(string) (string, error)
	env   func(string) string
	data  []string // where desktop files are, in the order they count
	apps  []string
	start func([]string) error
}

func here() machine {
	home, _ := os.UserHomeDir()
	m := machine{runtime.GOOS, exec.LookPath, os.Getenv, nil, []string{"/Applications", filepath.Join(home, "Applications"), filepath.Join(home, "Applications", "JetBrains Toolbox")}, launch}
	own, all := os.Getenv("XDG_DATA_HOME"), os.Getenv("XDG_DATA_DIRS")
	if own == "" {
		own = filepath.Join(home, ".local", "share")
	}
	if all == "" {
		all = "/usr/local/share:/usr/share"
	}
	for _, d := range append([]string{own}, append(filepath.SplitList(all), filepath.Join(home, ".local/share/flatpak/exports/share"), "/var/lib/flatpak/exports/share", "/var/lib/snapd/desktop")...) {
		if d = filepath.Join(d, "applications"); filepath.IsAbs(d) && !slices.Contains(m.data, d) {
			m.data = append(m.data, d)
		}
	}
	return m
}

// openers lists the editors that are installed, those with a window first.
func (m machine) openers() []Opener {
	out, links := []Opener{}, m.links()
	for i := range editors {
		e := &editors[i]
		cmd := m.find(e)
		if cmd == nil {
			continue
		}
		o := Opener{ID: e.id, Name: e.name, Term: e.term, Args: append(slices.Clone(cmd), e.args...), cmd: cmd, kind: e}
		if p, err := m.look(filepath.Base(cmd[0])); err == nil && p == cmd[0] {
			o.Args[0] = filepath.Base(p) // it's in PATH, so this is enough to type
		}
		if e.scheme != "" && (m.os != "linux" || links[e.scheme]) {
			o.URL = e.scheme + "://file"
		}
		out = append(out, o)
	}
	return out
}

func (m machine) find(e *editor) []string {
	for _, p := range e.programs {
		if path, err := m.look(p); err == nil {
			return []string{path}
		}
	}
	if m.os == "darwin" && e.app != "" {
		for _, d := range m.apps {
			if found, _ := filepath.Glob(filepath.Join(d, e.app)); len(found) > 0 {
				return found[len(found)-1:]
			}
		}
	}
	if m.os != "linux" {
		return nil
	}
	for _, name := range strings.Fields(e.desktop) {
		for _, d := range m.data {
			found, _ := filepath.Glob(filepath.Join(d, name))
			for _, f := range found {
				if cmd := command(desktop(f)["Exec"]); cmd != nil {
					if path, err := m.look(cmd[0]); err == nil {
						return append([]string{path}, cmd[1:]...)
					}
				}
			}
		}
	}
	return nil
}

// links are the schemes that a program of this machine has registered for.
func (m machine) links() map[string]bool {
	out := map[string]bool{}
	if m.os != "linux" {
		return out
	}
	for _, d := range m.data {
		found, _ := filepath.Glob(filepath.Join(d, "*.desktop"))
		for _, f := range found {
			for _, t := range strings.Split(desktop(f)["MimeType"], ";") {
				if s, ok := strings.CutPrefix(strings.TrimSpace(t), "x-scheme-handler/"); ok {
					out[s] = true
				}
			}
		}
	}
	return out
}

// desktop reads the main group of a desktop file.
func desktop(file string) map[string]string {
	b, _ := os.ReadFile(file)
	out, in := map[string]string{}, false
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			in = line == "[Desktop Entry]"
		} else if k, v, ok := strings.Cut(line, "="); ok && in {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// command splits the Exec of a desktop file into its arguments, up to the first that stands for files.
func command(s string) []string {
	var out []string
	for _, x := range regexp.MustCompile(`"((?:[^"\\]|\\.)*)"|[^\s"]+`).FindAllStringSubmatch(s, -1) {
		a := x[0]
		if a[0] == '"' {
			a = regexp.MustCompile(`\\(.)`).ReplaceAllString(x[1], "$1")
		}
		if strings.HasPrefix(a, "%") || strings.HasPrefix(a, "@@") {
			break
		}
		out = append(out, a)
	}
	return out
}

// argsAt puts a place into the arguments of an editor. Each stays one argument, whatever the path has in it.
func argsAt(args []string, file string, line, col int) []string {
	r := strings.NewReplacer("{file}", file, "{line}", strconv.Itoa(line), "{col}", strconv.Itoa(col), "{col0}", strconv.Itoa(col-1))
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = r.Replace(a)
	}
	return out
}

// Terminals, with what comes before the command to run.
var terminals = []struct {
	name string
	args []string
}{
	{"ghostty", []string{"-e"}}, {"kitty", nil}, {"alacritty", []string{"-e"}}, {"foot", nil}, {"wezterm", []string{"start", "--"}},
	{"ptyxis", []string{"--"}}, {"gnome-terminal", []string{"--"}}, {"konsole", []string{"-e"}}, {"xfce4-terminal", []string{"-x"}},
	{"urxvt", []string{"-e"}}, {"st", []string{"-e"}}, {"xterm", []string{"-e"}},
}

// terminal is a command that runs what follows it in a new terminal: the one the desktop is set to,
// the one of $TERMINAL, or one that is known.
func (m machine) terminal() ([]string, error) {
	if m.os == "darwin" {
		// Terminal and iTerm take only a line for the shell in their window. AppleScript quotes each argument for it.
		app, do := "Terminal", []string{`activate`, `do script c`}
		if m.env("TERM_PROGRAM") == "iTerm.app" {
			app, do = "iTerm", []string{`activate`, `set w to (create window with default profile)`, `tell current session of w to write text c`}
		}
		cmd := []string{"/usr/bin/osascript"}
		for _, l := range slices.Concat([]string{`on run argv`, `set c to "exec"`, `repeat with a in argv`, `set c to c & " " & quoted form of (a as text)`, `end repeat`, `tell application "` + app + `"`}, do, []string{`end tell`, `end run`}) {
			cmd = append(cmd, "-e", l)
		}
		return append(cmd, "--"), nil
	}
	if m.os == "windows" {
		if p, err := m.look("wt"); err == nil {
			return []string{p, "--"}, nil
		}
		return nil, errors.New("no Windows Terminal was found to run it in")
	}
	if p, err := m.look("xdg-terminal-exec"); err == nil {
		return []string{p}, nil
	}
	if own := m.env("TERMINAL"); own != "" {
		if p, err := m.look(own); err == nil {
			for _, t := range terminals {
				if t.name == filepath.Base(own) {
					return append([]string{p}, t.args...), nil
				}
			}
			return []string{p, "-e"}, nil
		}
	}
	for _, t := range terminals {
		if p, err := m.look(t.name); err == nil {
			return append([]string{p}, t.args...), nil
		}
	}
	return nil, errors.New("no terminal was found to run it in. Set TERMINAL to yours")
}

// errMoved says that a file isn't what was recorded, so a line of the trace may be another one in it.
var errMoved = errors.New("has changed since it was recorded, so the line may be another one")

// openIn opens a file of a trace in an editor of openers. A file that has changed gives errMoved and
// isn't opened, unless the reader wants it anyway.
func (m machine) openIn(t *Trace, id, file string, line, col int, anyway bool) error {
	src, ok := t.Files[file]
	if !ok || !filepath.IsLocal(filepath.FromSlash(file)) {
		return fmt.Errorf("%q isn't a file of this trace", file)
	}
	if line < 1 || line > strings.Count(src, "\n")+1 {
		return fmt.Errorf("%s has no line %d", file, line)
	}
	path, err := filepath.Abs(filepath.Join(t.Root, filepath.FromSlash(file)))
	if err != nil {
		return err
	}
	// A terminal on macOS types the command, and a line break in a name would end it.
	if strings.ContainsFunc(path, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return fmt.Errorf("the path of %q has control characters", file)
	}
	b, err := readInside(t.Root, file, maxSource)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s isn't there any more", path)
	} else if err != nil {
		return err
	}
	if string(b) != src && !anyway {
		return fmt.Errorf("%s %w", path, errMoved)
	}
	all := m.openers()
	i := slices.IndexFunc(all, func(o Opener) bool { return o.ID == id })
	if i < 0 {
		return fmt.Errorf("no editor %q was found here", id)
	}
	cmd := slices.Concat(all[i].cmd, argsAt(all[i].kind.args, path, line, max(1, col)))
	if all[i].Term {
		in, err := m.terminal()
		if err != nil {
			return err
		}
		cmd = append(in, cmd...)
	}
	return m.start(cmd)
}

// launch starts a program and doesn't wait for it to end, only a moment to hear if it can't run.
func launch(cmd []string) error {
	c := exec.Command(cmd[0], cmd[1:]...)
	group(c) // or Ctrl C for codetrace would reach the editor, too
	if err := c.Start(); err != nil {
		return err
	}
	end := make(chan error, 1)
	go func() { end <- c.Wait() }()
	select {
	case err := <-end:
		if err != nil {
			return fmt.Errorf("%s ended at once: %w", filepath.Base(cmd[0]), err)
		}
	case <-time.After(400 * time.Millisecond):
	}
	return nil
}

// Editing is what the page needs to open files: the editors, and what each file is like on this disk.
type Editing struct {
	Editors []Opener          `json:"editors"`
	Files   map[string]string `json:"-"` // a mark of what is in each. One that isn't there has none
}

// editing looks at the files of some traces, which are all of one directory. The page can go to
// others, so of a file that is none of what was recorded it learns only that.
func editing(m machine, ts ...*Trace) *Editing {
	e, marks := &Editing{m.openers(), map[string]string{}}, map[string]string{}
	for _, t := range ts {
		r, err := os.OpenRoot(t.Root)
		if err != nil {
			continue
		}
		for name, src := range t.Files {
			mark, ok := marks[name]
			if !ok {
				if f, err := openBelow(r, name, maxSource); err == nil {
					if b, err := readAll(f, name, maxSource); err == nil {
						mark = fileMark(b)
					}
				}
				marks[name] = mark
			}
			if mark == "" {
				continue
			}
			if mark == fileMark([]byte(src)) {
				e.Files[name] = mark
			} else if e.Files[name] == "" {
				e.Files[name] = "changed"
			}
		}
		r.Close()
	}
	return e
}

// fileMark tells whether a file on the disk is the one in the trace.
func fileMark(b []byte) string {
	h := fnv.New32a()
	h.Write(b)
	return fmt.Sprintf("%d-%x", len(b), h.Sum32())
}
