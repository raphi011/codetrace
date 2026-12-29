package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// What a review file says can be made up, all of it: recordings, results and checks fit together
// if somebody wants them to. This is how codetrace tells what it ran itself on this machine: it
// keeps the hash of each such finding in the user's cache, where a file has no say.

const sourceLimit = 8 << 20 // of a file that a fix changes

// mark is the hash of all that a finding says and brings, but for what loading works out anew. An
// edited result is another finding, even if its recordings are the ones made here.
func (f *Finding) mark(version int, root string) string {
	p := f.Proof
	p.Before, p.After, p.Here = nil, nil, false
	p.Changes = slices.Clone(p.Changes)
	for i := range p.Changes {
		p.Changes[i].Lines, p.Changes[i].Notes, p.Changes[i].New = nil, nil, false
	}
	b, err := json.Marshal([]any{version, root, f.Claims, p})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func ranPath(mark string) string {
	p := cachePath()
	if p == "" || mark == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(p), "ran", mark)
}

func ranHere(mark string) bool {
	p := ranPath(mark)
	if p == "" {
		return false
	}
	i, err := os.Lstat(p)
	return err == nil && i.Mode().IsRegular()
}

func keepRan(mark string) error {
	p := ranPath(mark)
	if p == "" {
		return errors.New("there is no cache directory")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, nil, 0o600)
}

// UnmarshalJSON reads a review that anybody can have written. What it says about itself, such as
// the lines of a change, is worked out anew from what a proof would run.
func (r *Review) UnmarshalJSON(b []byte) error {
	type plain Review
	if _, err := budgetFor(len(b), false).weigh(bytes.NewReader(b), r); err != nil {
		return err
	}
	if err := json.Unmarshal(b, (*plain)(r)); err != nil {
		return err
	}
	was := r.Review
	if was != reviewVersion && was != 2 { // 2 had each value where it was
		return nil // who reads it says that it's from another version
	}
	r.Review = reviewVersion
	r.Findings = slices.DeleteFunc(r.Findings, func(f *Finding) bool { return f == nil })
	left := budgetFor(len(b), true) // for all recordings that this machine didn't make
	for _, f := range r.Findings {
		p := &f.Proof
		p.Here = p.Packed != nil && ranHere(f.mark(was, r.Root))
		limit := left
		if p.Here {
			limit = nil
		}
		if err := p.unpack(limit, was); err != nil {
			return fmt.Errorf("the recordings of %s: %w", oneLine(f.ID), err)
		}
		if slices.Contains(p.Before, nil) || slices.Contains(p.After, nil) {
			return fmt.Errorf("the recordings of %s: one is empty", oneLine(f.ID))
		}
	}
	calmAll(oneLine, &r.Title, &r.Path, &r.Root)
	for id, n := range r.Attempts {
		if x := oneLine(id); x != id {
			delete(r.Attempts, id)
			r.Attempts[x] = n
		}
	}
	for _, f := range r.Findings {
		f.calm()
		p := &f.Proof
		if p.Before != nil {
			p.Runs = len(p.Before)
		}
		if p.Top == "" || r.Root == "" || !inside(p.Top, r.Root) {
			p.Top = r.Root
		}
		for i := range p.Changes {
			if err := p.Changes[i].work(r.Root, p, left); err != nil {
				return fmt.Errorf("the changes of %s: %w", f.ID, err)
			}
		}
	}
	return nil
}

func (f *Finding) calm() {
	calmAll(oneLine, &f.ID, &f.Kind, &f.Severity, &f.Title, &f.Claim, &f.Impact, &f.Expected.Direction)
	f.Expected.Value = text(calm(string(f.Expected.Value)))
	if s := f.Expected.Source; s != nil {
		calmAll(oneLine, &s.File, &s.Quote)
	}
	for _, x := range f.refs() {
		if x.e != nil {
			x.e.calm()
		}
	}
	for i := range f.Story {
		f.Story[i].calm()
	}
	p := &f.Proof
	o := &p.Options
	calmAll(oneLine, &p.Reason, &p.Command, &p.Adapter, &p.Top, &o.Run, &o.Pkg, &o.Lang, &o.Skip, &o.Focus, &o.Redact, &o.Copy, &o.With, &o.Env)
	for _, l := range [][]string{f.Hide, f.Ignore, f.Changed, p.Lost, p.Notes, p.Status, p.Tests.Before, p.Tests.After} {
		calmList(oneLine, l)
	}
	p.Git.calm()
	for k, v := range p.Env {
		if x, y := oneLine(k), oneLine(v); x != k || y != v {
			delete(p.Env, k)
			p.Env[x] = y
		}
	}
	for i := range p.Changes {
		p.Changes[i].File = oneLine(p.Changes[i].File)
	}
}

// work tells what a change does, from the bytes that would run. The file that it changes is the one
// on the disk. When that isn't what the proof had, only this machine's own recording is believed.
// It is taken from left, as many changes can name the same large file.
func (c *Change) work(root string, p *Proof, left *budget) error {
	h, had := p.Files[p.name(root, c.File)]
	var old []byte
	known, more := false, ""
	if c.Fix {
		b, err := readInside(root, c.File, sourceLimit)
		if known = err == nil && (!had || hash(b) == h) && !bytes.Equal(b, c.Data); known {
			old = b
		} else if had && p.Here && len(p.Before) > 0 {
			var s string
			s, known = p.Before[0].Files[c.File]
			old = []byte(s)
		}
		if had && !known {
			more = "changes a file that isn't here as it was then, so all of it is shown, not only what it changes"
		} else if !had && known {
			more = "is in the repository by now, and what is shown is how it differs"
		}
	}
	if n := len(old) + len(c.Data); !p.Here {
		n += 64 * (bytes.Count(old, []byte("\n")) + bytes.Count(c.Data, []byte("\n")))
		if err := spend(&left.memory, int64(n)); err != nil {
			return err
		}
	}
	notes, err := look(c.File, c.Data, !c.Fix)
	if known {
		was, _ := look(c.File, old, false)
		notes = slices.DeleteFunc(notes, func(n string) bool { return slices.Contains(was, n) })
	}
	if err != nil {
		notes = append(notes, err.Error())
	}
	if more != "" {
		notes = append(notes, more)
	}
	if !utf8.Valid(c.Data) || bytes.IndexByte(c.Data, 0) >= 0 {
		notes = append(notes, fmt.Sprintf("isn't text, but %d bytes", len(c.Data)))
	} else if strings.ContainsFunc(string(c.Data), slyInText) {
		notes = append(notes, "has characters that an editor doesn't show, or that turn text around")
	}
	calmList(oneLine, notes)
	c.New, c.Notes, c.Lines = !had && !known, notes, near(align(string(old), string(c.Data), !known))
	for i := range c.Lines {
		c.Lines[i].T = calmed(c.Lines[i].T, func(r rune) bool { return sly(r) && r != '\t' && r != '\r' })
	}
	return nil
}

// ---- the recordings of a proof

func (p Proof) pack() Proof {
	b := &bytes.Buffer{}
	z, err := gzip.NewWriterLevel(b, gzip.BestSpeed)
	must(err)
	must(json.NewEncoder(z).Encode(runs{p.Before, p.After}))
	must(z.Close())
	p.Before, p.After, p.Packed = nil, nil, b.Bytes()
	return p
}

// unpack reads the recordings, within a limit unless this machine made them.
func (p *Proof) unpack(left *budget, review int) error {
	if p.Packed == nil {
		return nil
	}
	size := int64(-1)
	if left != nil {
		z, err := gzip.NewReader(bytes.NewReader(p.Packed))
		if err != nil {
			return err
		}
		if size, err = left.weigh(z, wireRuns{}); err != nil {
			return err
		}
	}
	z, err := gzip.NewReader(bytes.NewReader(p.Packed))
	if err != nil {
		return err
	}
	var b []byte
	if size < 0 {
		b, err = io.ReadAll(z)
	} else {
		b = make([]byte, size)
		_, err = io.ReadFull(z, b)
	}
	if err != nil {
		return err
	}
	rs, err := readRuns(b, review, left)
	p.Before, p.After, p.Packed = rs.Before, rs.After, nil
	return err
}

// ---- running somebody else's

// asks tells what verify would run, and fails unless the user wants that.
func (r *Review) asks(file string, fs []*Finding, yes bool) error {
	fmt.Print(row("%s has %s that this machine didn't run. To check that, codetrace runs the tests in the file.", file, count(len(fs), "finding", "findings")))
	fmt.Print("They are programs and can do all that you can: nothing keeps them in the copy. Read them first.\n\n")
	fmt.Print(row("  code      %s, in copies", r.Root))
	for _, f := range fs {
		o := f.Proof.Options
		if err := o.safe(); err != nil {
			return fmt.Errorf("%s: %w", f.ID, err)
		}
		a, err := pick(o.Lang, r.Root)
		if err != nil {
			return fmt.Errorf("%s: %w", f.ID, err)
		}
		fmt.Print("\n", row("%s", f.ID))
		say := func(name, v string) {
			if v != "" {
				fmt.Print(row("  %-9s %s", name, v))
			}
		}
		say("test", o.Run)
		say("-pkg", o.Pkg)
		if e, ok := a.(external); ok {
			say("PROGRAM", e.path+", which isn't part of codetrace: the file asks for it with -lang "+o.Lang)
		} else {
			say("adapter", a.name()+", built in")
		}
		say("-times", fmt.Sprint(o.Times))
		if o.Timeout != 0 && o.Timeout != defaultLimit {
			say("-timeout", brisk(o.Timeout))
		}
		say("-copy", o.Copy)
		say("-with", o.With)
		say("-env", o.Env)
		say("-skip", o.Skip)
		say("-focus", o.Focus)
		say("-redact", o.Redact)
		for _, c := range f.Proof.Changes {
			kind := "adds"
			if c.Fix {
				kind = "fix"
			}
			say(kind, fmt.Sprintf("%s, %s", c.File, count(bytes.Count(c.Data, []byte("\n")), "line", "lines")))
			for _, n := range c.Notes {
				say("", "  "+n)
			}
		}
	}
	fmt.Print("\n", row("To read the files: codetrace review view -t '%s'", file))
	if yes {
		return nil
	}
	no := errors.New("nothing was run. Once the tests were read, answer yes here, or give -yes where nobody can answer")
	if i, err := os.Stdin.Stat(); err != nil || i.Mode()&os.ModeCharDevice == 0 {
		return no
	}
	fmt.Print("Run them? [y/N] ")
	var s string
	fmt.Scanln(&s)
	if s = strings.ToLower(s); s != "y" && s != "yes" {
		return no
	}
	return nil
}

// row is one line of output, whatever is put into it.
func row(f string, a ...any) string { return oneLine(fmt.Sprintf(f, a...)) + "\n" }

// safe tells whether the options can only be what they are meant for: a value that starts with a
// dash would be a flag of the program that gets it.
func (o Options) safe() error {
	for _, x := range [][2]string{{"-run", o.Run}, {"-pkg", o.Pkg}, {"-lang", o.Lang}, {"-with", o.With}} {
		if strings.HasPrefix(x[1], "-") || strings.ContainsFunc(x[1], sly) {
			return fmt.Errorf("%s can't be %q", x[0], x[1])
		}
	}
	if o.Timeout < 0 {
		return fmt.Errorf("-timeout can't be %s", o.Timeout)
	}
	if o.Times < 1 || o.Times > maxTimes {
		return fmt.Errorf("-times must be 1 to %d, not %d", maxTimes, o.Times)
	}
	return nil
}

// hashInside is the hash of a file below dir, as hashBelow.
func hashInside(dir, name string) string {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return ""
	}
	defer r.Close()
	left := int64(copyLimit)
	return hashBelow(r, name, &left)
}

// hashBelow is empty for a file that isn't there or that a review can't name. It takes the size from left.
func hashBelow(root *os.Root, name string, left *int64) string {
	f, err := openBelow(root, path.Clean(name), *left)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, *left))
	if *left -= n; err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:32]
}
