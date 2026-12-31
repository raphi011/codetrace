package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"time"
)

// mcp gives an agent the trace or the review, and with -root the files of one folder, over the Model Context
// Protocol. All of it only reads.
func mcp(args []string) {
	dir := ""
	path := fileOf("mcp", args, func(f *flag.FlagSet) {
		f.StringVar(&dir, "root", "", "folder whose files can be read, too")
	})
	b, err := os.ReadFile(path)
	must(err)
	self, err := os.Executable()
	must(err)
	var files *folder
	if dir != "" {
		r, err := os.OpenRoot(dir)
		must(err)
		files = &folder{r}
	}
	mcpLoop(os.Stdin, os.Stdout, files, isReview(b), func(run string, args ...string) string {
		b, err := exec.Command(self, append(args, "-t", path+run)...).CombinedOutput()
		if err != nil && len(b) == 0 {
			return err.Error()
		}
		return string(b)
	})
}

type toolArgs struct {
	All                 bool
	IDs                 []int
	Round               int
	Path, Pattern, Glob string
	From, To            int
	Finding, Run        string
	Object              int
	Type                string
	Function            string
	ID, Line            int
	Name                string
}

const maxTool = 40000 // characters of one result

func mcpLoop(in io.Reader, out io.Writer, files *folder, review bool, run func(string, ...string) string) {
	type obj = map[string]any
	tool := func(name, about string, need []string, props obj) obj {
		return obj{"name": name, "description": about, "inputSchema": obj{"type": "object", "required": need, "properties": props}, "annotations": obj{"readOnlyHint": true}}
	}
	is := func(kind, about string) obj { return obj{"type": kind, "description": about} }
	tools := []obj{
		tool("outline", "The call tree of the recorded test, with the ID, arguments and results of each call.", []string{},
			obj{"all": is("boolean", "Also calls outside the focus, and what hidden calls called")}),
		tool("show", "Recorded calls in full: the lines that ran, the values on them, arguments and results.", []string{"ids"},
			obj{"ids": obj{"type": "array", "items": obj{"type": "integer"}, "description": "IDs from outline"}, "round": is("integer", "For long loops: the round to show")}),
		tool("behaviour", "What one function did over all its calls in this recording: the ways through it with example arguments and results, errors, the same arguments with other results, callers and callees. It is what was seen, not a specification.", []string{"function"},
			obj{"function": is("string", "Name as in outline, such as Service.Create, or a place such as orders/orders.go:40")}),
		tool("origin", "Experimental. Where a recorded value came from: the assignments, results and arguments that it was made of, back to the literals and to what came from outside. It says unknown, and why, where nothing proves the next step. It is worked out from the recording and the source and can still be wrong: check the lines it names with show before you rely on it.", []string{"id", "name"},
			obj{"id": is("integer", "ID of the call, from outline"), "name": is("string", "The value as show names it, such as total, order.Total or items[0].Qty, or return, or return.1 for the second result"),
				"line": is("integer", "The value that the name got on this line. Without it, the last one"), "round": is("integer", "In this round of the loop around the line")}),
	}
	tools = append(tools, tool("history", "The state of objects over time. Without an ID: the objects whose fields were seen to change. With one, as in Order #3: where it was first seen, each change with the line that made it or the two places it was between, and where it was passed.", []string{},
		obj{"object": is("integer", "ID of an object: the number behind its type, which show and this list have"), "type": is("string", "Only list objects of this type, such as Order"), "all": is("boolean", "Also objects without a change, and where one was only a part of what was passed")}))
	if review {
		for _, t := range tools {
			in := t["inputSchema"].(obj)
			in["required"] = append(in["required"].([]string), "finding")
			props := in["properties"].(obj)
			props["finding"] = is("string", "ID of the finding")
			props["run"] = obj{"type": "string", "enum": []string{"before", "after"}, "description": "after is the one with the fix, before is the default"}
		}
		tools = append(tools, tool("findings", "The findings of the review: what was measured for each, and what the reviewer says.", []string{}, obj{}))
	}
	if files != nil {
		tools = append(tools,
			tool("list", "The files and folders in a folder of the project.", []string{}, obj{"path": is("string", "Folder, from the project's top. Empty for the top")}),
			tool("read", "A text file of the project with line numbers.", []string{"path"}, obj{"path": is("string", "File, from the project's top"), "from": is("integer", "First line"), "to": is("integer", "Last line")}),
			tool("grep", "The lines in the project's files that match a regular expression (Go syntax).", []string{"pattern"}, obj{"pattern": is("string", "Regular expression"), "path": is("string", "Only in this folder or file"), "glob": is("string", "Only in files with such a name, with * for anything")}))
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(nil, 1<<20)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		var m struct {
			ID     json.RawMessage
			Method string
			Params struct {
				Version   string `json:"protocolVersion"`
				Name      string
				Arguments toolArgs
			}
		}
		err := json.Unmarshal(sc.Bytes(), &m)
		if m.ID == nil {
			continue // a notification
		}
		answer := func(k string, v any) { enc.Encode(obj{"jsonrpc": "2.0", "id": m.ID, k: v}) }
		p, a := m.Params, m.Params.Arguments
		switch {
		case err != nil:
			answer("error", obj{"code": -32602, "message": err.Error()})
		case m.Method == "initialize":
			answer("result", obj{"protocolVersion": p.Version, "capabilities": obj{"tools": obj{}}, "serverInfo": obj{"name": "codetrace", "version": "1"}})
		case m.Method == "ping":
			answer("result", obj{})
		case m.Method == "tools/list":
			answer("result", obj{"tools": tools})
		case m.Method == "tools/call" && slices.ContainsFunc(tools, func(t obj) bool { return t["name"] == p.Name }):
			s, err, of := "", error(nil), ""
			if review && p.Name != "findings" {
				if of = "#" + a.Finding; a.Run != "" {
					of += "/" + a.Run
				}
			}
			switch p.Name {
			case "findings":
				s = run("", "review")
			case "outline":
				args := []string{"outline"}
				if a.All {
					args = append(args, "-all")
				}
				s = run(of, args...)
			case "show":
				args := []string{"show"}
				if a.Round > 0 {
					args = append(args, "-round", fmt.Sprint(a.Round))
				}
				for _, i := range a.IDs {
					args = append(args, fmt.Sprintf("#%d", i))
				}
				if s = "Give the IDs of calls from outline."; len(a.IDs) > 0 {
					s = run(of, args...)
				}
			case "history":
				args := []string{"history"}
				if a.All {
					args = append(args, "-all")
				}
				if a.Type != "" {
					args = append(args, "-type="+a.Type)
				}
				if a.Object > 0 {
					args = append(args, fmt.Sprint(a.Object))
				}
				s = run(of, args...)
			case "behaviour":
				// never from the index: other recordings can show what is hidden in this one. A name that looks like an option isn't one.
				if s = "Give the name of a function from outline."; a.Function != "" && !strings.HasPrefix(a.Function, "-") {
					s = run(of, "behaviour", a.Function)
				}
			case "origin":
				if strings.HasPrefix(a.Name, "-") {
					err = errors.New("a value's name can't begin with -")
					break
				}
				s = run(of, "origin", fmt.Sprintf("-line=%d", a.Line), fmt.Sprintf("-round=%d", a.Round), fmt.Sprintf("#%d", a.ID), a.Name)
			case "list":
				s, err = files.list(a.Path)
			case "read":
				s, err = files.read(a.Path, a.From, a.To)
			case "grep":
				s, err = files.grep(a.Pattern, a.Path, a.Glob)
			}
			if err != nil {
				s = err.Error()
			}
			answer("result", obj{"content": []obj{{"type": "text", "text": short(s, maxTool)}}, "isError": err != nil})
		case m.Method == "tools/call":
			answer("error", obj{"code": -32602, "message": "no such tool"})
		default:
			answer("error", obj{"code": -32601, "message": "no such method"})
		}
	}
}

// folder is what an agent may read. os.Root keeps to it: a link that leads outside is refused,
// also one that is put there meanwhile.
type folder struct{ *os.Root }

const (
	maxFile  = 2 << 20 // larger files aren't read
	maxList  = 500
	maxLines = 1500
	maxHits  = 200

	// of a search
	maxSearch  = 10 * time.Second
	maxWidth   = 2000 // characters of a line
	maxPattern = 1000
	maxProgram = 2000 // steps that a pattern is made of
)

// clean turns a path from an agent into one below the top. What git keeps for itself can hold
// passwords for its servers, and isn't source.
func clean(p string) (string, error) {
	p = path.Clean(filepath.ToSlash(strings.TrimSpace(p)))
	if p == "/" || p == "" {
		p = "."
	}
	if !filepath.IsLocal(p) {
		return "", errors.New("only paths in the project can be read, written from its top")
	}
	return p, nil
}

var errGit = errors.New(".git can't be read")

// real is where a path from an agent leads to, below the top. The folder says which names are .git:
// a link, another case or a short name on Windows can lead there, too.
func (f *folder) real(p string) (string, error) {
	p, err := clean(p)
	if err != nil {
		return "", err
	}
	at, links := ".", 0
	for todo := strings.Split(p, "/"); len(todo) > 0; {
		name := todo[0]
		todo = todo[1:]
		if name == "" || name == "." {
			continue
		}
		q := path.Join(at, name)
		if !filepath.IsLocal(q) {
			return "", errors.New(p + " leads out of the project")
		}
		s, err := f.Lstat(q)
		if err != nil {
			return "", err
		}
		if git, err := f.Lstat(path.Join(path.Dir(q), ".git")); hidden(q) || err == nil && os.SameFile(s, git) {
			return "", errGit
		}
		if s.Mode()&fs.ModeSymlink == 0 {
			at = q
			continue
		}
		to, err := f.Readlink(q)
		if err != nil {
			return "", err
		}
		if links++; links > 40 || filepath.IsAbs(to) {
			return "", errors.New(p + " leads out of the project")
		}
		todo = append(strings.Split(filepath.ToSlash(to), "/"), todo...)
	}
	return at, nil
}
func hidden(p string) bool {
	return slices.ContainsFunc(strings.Split(p, "/"), func(s string) bool { return strings.EqualFold(s, ".git") })
}

// text reads a file, if it's one with text.
func (f *folder) text(p string) (string, error) {
	r, err := openBelow(f.Root, p, maxFile)
	if err != nil {
		return "", err
	}
	b, err := readAll(r, p, maxFile)
	if err != nil {
		return "", err
	}
	if strings.IndexByte(string(b[:min(len(b), 8000)]), 0) >= 0 {
		return "", errors.New(p + " isn't text")
	}
	return string(b), nil
}

func (f *folder) list(p string) (string, error) {
	p, err := f.real(p)
	if err != nil {
		return "", err
	}
	if s, err := f.Stat(p); err != nil || !s.IsDir() {
		return "", errors.New(p + " isn't a folder")
	}
	d, err := f.OpenFile(p, os.O_RDONLY|noWait, 0)
	if err != nil {
		return "", err
	}
	defer d.Close()
	es, err := d.ReadDir(-1)
	if err != nil {
		return "", err
	}
	slices.SortFunc(es, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	var b strings.Builder
	for i, e := range es {
		if i == maxList {
			fmt.Fprintf(&b, "(cut, there are %d more)\n", len(es)-i)
			break
		}
		b.WriteString(e.Name())
		if e.IsDir() {
			b.WriteString("/")
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

func (f *folder) read(p string, from, to int) (string, error) {
	p, err := f.real(p)
	if err != nil {
		return "", err
	}
	s, err := f.text(p)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	from = max(from, 1)
	if to < 1 || to > len(lines) {
		to = len(lines)
	}
	var b strings.Builder
	for i := from; i <= to; i++ {
		if i-from == maxLines || b.Len() > maxTool*3/4 {
			fmt.Fprintf(&b, "(cut at line %d of %d, read on with from)\n", i, len(lines))
			break
		}
		fmt.Fprintf(&b, "%d\t%s\n", i, short(lines[i-1], 2000))
	}
	if b.Len() == 0 {
		return fmt.Sprintf("%s has %d lines.", p, len(lines)), nil
	}
	return b.String(), nil
}

func (f *folder) grep(pattern, p, glob string) (string, error) {
	re, err := patternOf(pattern)
	if err != nil {
		return "", err
	}
	if _, err := path.Match(glob, ""); err != nil {
		return "", err
	}
	if p, err = f.real(p); err != nil {
		return "", err
	}
	var b strings.Builder
	hits, long, end := 0, 0, time.Now().Add(maxSearch)
	stop, late := errors.New(""), "(cut, this took too long: search in a folder)\n"
	err = fs.WalkDir(f.FS(), p, func(q string, e fs.DirEntry, err error) error {
		switch {
		case err != nil && q == p:
			return err
		case err != nil:
			return nil
		case time.Now().After(end):
			b.WriteString(late)
			return stop
		case e.IsDir() && (hidden(q) || e.Name() == "node_modules"):
			return fs.SkipDir
		case !e.Type().IsRegular() || hidden(q):
			return nil
		}
		if ok, _ := path.Match(glob, e.Name()); glob != "" && !ok {
			return nil
		}
		s, err := f.text(q)
		if err != nil {
			return nil
		}
		for i, l := range strings.Split(s, "\n") {
			if i%16 == 0 && time.Now().After(end) {
				b.WriteString(late)
				return stop
			}
			if len(l) > maxWidth {
				l = l[:maxWidth]
				long++
			}
			if !re.MatchString(l) {
				continue
			}
			if hits++; hits > maxHits || b.Len() > maxTool*3/4 {
				b.WriteString("(cut, there are more: search for something narrower)\n")
				return stop
			}
			fmt.Fprintf(&b, "%s:%d: %s\n", q, i+1, cut(l, 300))
		}
		return nil
	})
	if err != nil && err != stop {
		return "", err
	}
	if b.Len() == 0 {
		b.WriteString("Nothing matches. Files over 2 MB, .git and node_modules aren't searched.")
	}
	if long > 0 {
		fmt.Fprintf(&b, "(there are %d long lines, of which only the first %d characters were searched)\n", long, maxWidth)
	}
	return b.String(), nil
}

// patternOf refuses a pattern that is costly: matching takes its size times that of the line.
func patternOf(s string) (*regexp.Regexp, error) {
	if len(s) > maxPattern {
		return nil, fmt.Errorf("the pattern is too long, it can have %d characters", maxPattern)
	}
	t, err := syntax.Parse(s, syntax.Perl)
	if err != nil {
		return nil, err
	}
	if p, err := syntax.Compile(t.Simplify()); err != nil {
		return nil, err
	} else if len(p.Inst) > maxProgram {
		return nil, errors.New("the pattern is too costly, use smaller repetitions")
	}
	return regexp.Compile(s)
}
