package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The two ends of what is compared, each as a copy. A commit is read from git's store and never checked out, so the repository, its
// branches and its working tree stay as they are. Names of branches and files can be anybody's, so git gets them where they can only be names.

// Side is one end.
type Side struct {
	Name    string `json:"name"`             // how it was found or named
	Commit  string `json:"commit,omitempty"` // all of its hash. That of the working tree is what it began from
	Subject string `json:"subject,omitempty"`
	Tree    bool   `json:"tree,omitempty"` // the working tree, with what isn't committed
}

func (s Side) String() string {
	if s.Tree {
		return s.Name
	}
	return fmt.Sprintf("%s, %s (%s)", s.Name, s.Commit[:min(10, len(s.Commit))], s.Subject)
}

func (s Side) git() *Git {
	if s.Commit == "" {
		return nil
	}
	return &Git{Commit: s.Commit, Subject: s.Subject, Dirty: s.Tree}
}

// commitOf is the hash of a commit that somebody named. From then on only the hash goes to git.
func commitOf(dir, ref string) (string, error) {
	if ref == "" || strings.HasPrefix(ref, "-") || strings.ContainsFunc(ref, sly) {
		return "", fmt.Errorf("%q can't be the name of a commit", ref)
	}
	s, err := gitOut(dir, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if s = strings.TrimSpace(s); err != nil || !fullHash(s) {
		return "", fmt.Errorf("git knows no commit %s", ref)
	}
	return s, nil
}

func fullHash(s string) bool {
	return len(s) >= 40 && !strings.ContainsFunc(s, func(r rune) bool { return !strings.ContainsRune("0123456789abcdef", r) })
}

func subjectOf(dir, commit string) string {
	s, _ := gitOut(dir, "log", "-1", "--no-show-signature", "--format=%s", commit, "--")
	return oneLine(strings.TrimSpace(s))
}

// mainNames are what a branch is called that others start from.
var mainNames = []string{"main", "master", "develop", "development", "trunk"}

// bothEnds finds what to compare. The base is where the head left the main branch, or the commit that was named. Where that place isn't
// known, or there are several, it fails: another base would show what others did as if the head had taken it back.
func bothEnds(dir, base, head string, own []string) (b, h Side, warn []string, err error) {
	fail := func(f string, a ...any) (Side, Side, []string, error) { return b, h, nil, fmt.Errorf(f, a...) }
	at, err := commitOf(dir, "HEAD")
	if err != nil {
		return fail("%s has no git repository with a commit, so there is nothing to compare with", dir)
	}
	top, err := topOf(dir, "")
	if err != nil {
		return b, h, nil, err
	}
	if head == "" {
		if h = (Side{Name: "HEAD", Commit: at}); status(top, own) != nil {
			h.Name, h.Tree = "the working tree", true
		}
	} else {
		h.Name = head
		if h.Commit, err = commitOf(dir, head); err != nil {
			return b, h, nil, err
		}
	}
	h.Subject = subjectOf(dir, h.Commit)
	s, _ := gitOut(dir, "rev-parse", "--is-shallow-repository")
	shallow := strings.TrimSpace(s) == "true"
	meet := func(c string) (all []string) { // the last commits that both have
		s, err := gitOut(dir, "merge-base", "--all", h.Commit, c)
		if err != nil {
			return nil
		}
		for _, l := range strings.Fields(s) {
			if fullHash(l) {
				all = append(all, l)
			}
		}
		return
	}
	const deeper = "This clone is shallow, so git doesn't know where %s left %s. Get the rest with git fetch --unshallow"
	few := func(l []string) string {
		if len(l) > 5 {
			return fmt.Sprintf("%s and %d more", strings.Join(l[:5], ", "), len(l)-5)
		}
		return strings.Join(l, ", ")
	}
	called := func(c string) string { return strings.TrimSpace(c[:10] + " " + oneLine(cut(subjectOf(dir, c), 60))) }
	// extra is what a comparison with one of several places tells beside what the head did: what both got through the other places.
	extra := func(c string, all []string) string {
		args, l := []string{"rev-list", "--count"}, []string{}
		for _, o := range all {
			if o != c {
				args, l = append(args, o), append(l, called(o))
			}
		}
		n, err := gitOut(dir, append(args, "^"+c, "--")...)
		k, no := strconv.Atoi(strings.TrimSpace(n))
		if err != nil || no != nil {
			return "what both have through " + few(l)
		}
		return fmt.Sprintf("%s that both have through %s", count(k, "commit", "commits"), few(l))
	}
	several := func(all []string, name string) error {
		var b strings.Builder
		fmt.Fprintf(&b, "%s and %s were merged into each other, so there are several places where they parted. Name one of them with -base. With each of them some of what both have already is told as if %s had done it:", h.Name, name, h.Name)
		for i, c := range all {
			if i == 5 {
				fmt.Fprintf(&b, "\n  and %d more: git merge-base --all %s %s", len(all)-5, inShell(cmp.Or(head, "HEAD")), inShell(name))
				break
			}
			fmt.Fprintf(&b, "\n  -base %s (%s): %s", c[:10], oneLine(cut(subjectOf(dir, c), 60)), extra(c, all))
		}
		return errors.New(b.String())
	}
	full := func(ref string) string {
		s, err := gitOut(dir, "rev-parse", "--symbolic-full-name", "--verify", "--quiet", "--end-of-options", ref)
		if err != nil || !strings.HasPrefix(s, "refs/") {
			return ""
		}
		return strings.TrimSpace(s)
	}
	here, _ := gitOut(dir, "symbolic-ref", "--quiet", "HEAD")
	here = strings.TrimSpace(here)
	mine := here
	if head != "" && h.Commit != at {
		mine = "refs/heads/" + head
	}
	// same tells that a branch elsewhere is the copy of this one. main compares with that, but develop with main.
	same := func(r string) bool {
		n := r[strings.LastIndex(r, "/")+1:]
		return n != "main" && n != "master" && mine == "refs/heads/"+n
	}
	// Branches that the head can have been made from. Of a fork, origin can be far behind.
	refs := []string{full("refs/remotes/origin/HEAD"), full("refs/remotes/upstream/HEAD")}
	for _, n := range mainNames {
		for _, in := range []string{"refs/remotes/origin/", "refs/remotes/upstream/", "refs/heads/"} {
			if in == "refs/heads/" || !same(in+n) {
				refs = append(refs, in+n)
			}
		}
	}
	if r := full(strings.TrimPrefix(mine, "refs/heads/") + "@{upstream}"); slices.Contains(mainNames, r[strings.LastIndex(r, "/")+1:]) && !same(r) { // any other can be the copy of the same branch
		refs = append(refs, r)
	}
	type left struct {
		name   string
		n      int // commits since
		places []string
	}
	var mains []left
	alone := "" // one that has no commit in common with the head
	for i, r := range refs {
		if r == "" || slices.Contains(refs[:i], r) || r == mine {
			continue // it is what is compared
		}
		c, err := commitOf(dir, r)
		if err != nil {
			continue
		}
		short := strings.TrimPrefix(strings.TrimPrefix(r, "refs/heads/"), "refs/remotes/")
		all := meet(c)
		if all == nil {
			alone = cmp.Or(alone, short)
			continue
		}
		s, err := gitOut(dir, "rev-list", "--count", h.Commit, "^"+c, "--")
		n, no := strconv.Atoi(strings.TrimSpace(s))
		if n == 0 && i > 1 && !h.Tree && !slices.Contains([]string{"main", "master"}, short[strings.LastIndex(short, "/")+1:]) {
			continue // all of it is in develop already, so there it would change nothing
		}
		if err == nil && no == nil {
			mains = append(mains, left{short, n, all})
		}
	}
	if base != "" {
		c, err := commitOf(dir, base)
		if err != nil {
			return b, h, nil, err
		}
		b.Name = base
		switch all := meet(c); {
		case all == nil && shallow:
			return fail(deeper, h.Name, base)
		case all == nil:
			warn = append(warn, fmt.Sprintf("%s and %s have no commit in common. So what only %s has is told as if it had been taken away.", base, h.Name, base))
		case len(all) > 1:
			return b, h, nil, several(all, base)
		case all[0] != c:
			b.Name, c = "where "+h.Name+" left "+base, all[0]
		}
		b.Commit = c
		for _, m := range mains {
			if len(m.places) > 1 && slices.Contains(m.places, c) {
				warn = append(warn, fmt.Sprintf("%s is only one of %d places where %s and %s parted, as they were merged into each other. So it is also told as if %s had done it: %s.", c[:10], len(m.places), h.Name, m.name, h.Name, extra(c, m.places)))
				break
			}
		}
	} else {
		var near *left
		for i := range mains {
			if m := &mains[i]; near == nil || m.n < near.n {
				near = m
			}
		}
		switch {
		case near != nil && len(near.places) > 1:
			return b, h, nil, several(near.places, near.name)
		case near != nil:
			b.Name, b.Commit = "where "+h.Name+" left "+near.name, near.places[0]
		case alone != "" && shallow:
			return fail(deeper, h.Name, alone)
		case h.Tree:
			b.Name, b.Commit = "HEAD", at
			if !slices.Contains(mainNames, strings.TrimPrefix(here, "refs/heads/")) {
				warn = append(warn, "There is no main branch here to compare with, such as main or develop, so only what isn't committed is told. If this branch has commits of its own, name with -base what it was made from.")
			}
		default:
			return fail("there is no main branch to compare with. Name a commit with -base")
		}
	}
	if b.Commit == h.Commit && h.Tree {
		b.Name = "HEAD"
	} else if b.Commit == h.Commit {
		return fail("%s and the base are the same commit, %s, so nothing changed. Name another one with -base or -head", h.Name, b.Commit[:10])
	} else if shallow {
		warn = append(warn, "This clone is shallow. If a merge is among the commits that it lacks, the head left the main branch later than it looks, and changes by others are told as its own.")
	}
	b.Subject = subjectOf(dir, b.Commit)
	return b, h, warn, nil
}

const blobsAtOnce = 64 << 20

// commitSnapshot copies the files of a commit. What git's filters would do to them, such as fetching large files, isn't done.
// With names what to take from the working tree, as in takeSnapshot. subs gets the submodules, which git's store doesn't have.
func commitSnapshot(root, commit, with string) (s *snapshot, subs map[string]string, err error) {
	top, err := topOf(root, "")
	if err != nil {
		return nil, nil, err
	}
	s, subs = &snapshot{top: top, root: root, files: map[string]string{}, links: map[string]string{}}, map[string]string{}
	if s.rel, err = filepath.Rel(top, root); err != nil {
		return nil, nil, err
	}
	out, err := gitOut(top, "ls-tree", "-r", "-z", "-l", "--full-tree", commit)
	if err != nil {
		return nil, nil, fmt.Errorf("git can't list the files of %s: %w", commit, err)
	}
	var list []blob
	var more []entry
	total := int64(0)
	for _, l := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		head, name, ok := strings.Cut(l, "\t")
		f := strings.Fields(head)
		if !ok || len(f) != 4 {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(name)) || slices.ContainsFunc(strings.Split(name, "/"), func(p string) bool { return strings.EqualFold(p, ".git") }) {
			return nil, nil, fmt.Errorf("%s has a file named %s, which no repository should have", commit[:10], oneLine(name))
		}
		if f[1] == "commit" {
			subs[name] = f[2]
			if p := filepath.Join(top, filepath.FromSlash(name)); hasGit(p) {
				if _, files, err := listing(p, p, false); err == nil {
					for _, x := range files {
						more = append(more, entry{x, x})
					}
				}
			}
			continue
		}
		b := blob{mode: f[0], hash: f[2], name: name}
		if b.size, err = strconv.ParseInt(f[3], 10, 64); err != nil || f[1] != "blob" || !fullHash(b.hash) {
			return nil, nil, fmt.Errorf("git says something new of %s", oneLine(name))
		}
		if total += b.size; total > copyLimit {
			return nil, nil, fmt.Errorf("%s has more than %d MB to copy", commit[:10], copyLimit>>20)
		}
		list = append(list, b)
	}
	if err := s.fill(nil); err != nil {
		return nil, nil, err
	}
	if err := s.take(list, commit[:10], commit); err != nil {
		return nil, nil, err
	}
	asked, err := s.asked(with)
	if err != nil {
		return nil, nil, err
	}
	return s, subs, s.lay(append(more, asked...))
}

// blob is a file in git's store.
type blob struct {
	mode, hash, name string
	size             int64
}

// take writes files of git's store into the copy, as they are there. of is what they are from, and commit the one whose time they get.
func (s *snapshot) take(list []blob, of, commit string) error {
	if s.stored == nil {
		s.stored = map[string]string{}
	}
	to, err := os.OpenRoot(s.base)
	if err != nil {
		return err
	}
	defer to.Close()
	// All of a commit gets its time, so that a test which asks for that of a file only has to run again for another commit.
	said, err := gitOut(s.top, "log", "-1", "--no-show-signature", "--format=%ct", commit, "--")
	if err != nil {
		return err
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(said), 10, 64)
	if err != nil {
		return fmt.Errorf("git doesn't tell the time of %s", commit[:10])
	}
	made := time.Unix(sec, 0)
	links := map[string]string{}
	for len(list) > 0 {
		n, size := 0, int64(0)
		var ask strings.Builder
		for n < len(list) && (n == 0 || size+list[n].size < blobsAtOnce) {
			ask.WriteString(list[n].hash + "\n")
			size += list[n].size
			n++
		}
		env, err := safeGit(os.Environ(), s.top, false)
		if err != nil {
			return err
		}
		said, err := feedGit(env, s.top, strings.NewReader(ask.String()), "cat-file", "--batch")
		if err != nil {
			return fmt.Errorf("git can't read the files of %s: %w", of, err)
		}
		for _, b := range list[:n] {
			head := fmt.Sprintf("%s blob %d\n", b.hash, b.size)
			if !strings.HasPrefix(said, head) || int64(len(said)) < int64(len(head))+b.size+1 {
				return fmt.Errorf("git doesn't have %s in %s here", oneLine(b.name), of)
			}
			data := said[len(head) : int64(len(head))+b.size]
			said = said[int64(len(head))+b.size+1:]
			name := filepath.FromSlash(b.name)
			if err := to.MkdirAll(filepath.Dir(name), 0o700); err != nil {
				return err
			}
			if b.mode == "120000" {
				links[b.name] = data
				s.point(b.name, data)
				continue
			}
			mode := os.FileMode(0o600)
			if b.mode == "100755" {
				mode = 0o700
			}
			w, err := to.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			_, err = io.WriteString(w, data)
			if err = errors.Join(err, w.Close(), to.Chtimes(name, made, made)); err != nil {
				return err
			}
			s.files[b.name], s.stored[b.name] = hash([]byte(data)), b.hash
		}
		list = list[n:]
	}
	return s.link(to, links)
}

// link makes the links of a commit, and takes away those that lead out of the copy or nowhere. One can lead through another.
func (s *snapshot) link(to *os.Root, links map[string]string) error {
	for name, at := range links {
		if at == "" || filepath.IsAbs(filepath.FromSlash(at)) || path.IsAbs(at) || strings.Contains(at, "\x00") {
			s.left = append(s.left, name)
			continue
		}
		if err := to.Symlink(filepath.FromSlash(at), filepath.FromSlash(name)); err != nil {
			return err
		}
		s.links[name] = filepath.FromSlash(at)
	}
	for again := true; again; {
		again = false
		for name := range s.links {
			at, err := filepath.EvalSymlinks(filepath.Join(s.base, filepath.FromSlash(name)))
			if err == nil && inside(s.base, at) {
				continue
			}
			if err := to.Remove(filepath.FromSlash(name)); err != nil {
				return err
			}
			delete(s.links, name)
			s.left, again = append(s.left, name), true
		}
	}
	slices.Sort(s.left)
	return nil
}

// strangers are who else than the user wrote the commits between two, as those say it.
func strangers(dir, base, head string) (who []string) {
	me, _ := gitOut(dir, "config", "--get", "user.email")
	s, err := gitOut(dir, "log", "--no-show-signature", "--format=%ae", base+".."+head, "--")
	if err != nil {
		return []string{"somebody, as git can't tell"}
	}
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if l != "" && !strings.EqualFold(l, strings.TrimSpace(me)) && !slices.Contains(who, l) {
			who = append(who, l)
		}
	}
	return who
}

// contains tells whether a commit is another one or among those before it.
func contains(dir, commit, before string) bool {
	s, err := gitOut(dir, "merge-base", commit, before)
	return err == nil && strings.TrimSpace(s) == before
}

// treeSnapshot copies the working tree, with the files that a sparse checkout leaves out as git has them: they aren't gone.
func treeSnapshot(root, with string, own ...string) (*snapshot, error) {
	s, err := takeSnapshot(root, "", with, own...)
	if err != nil || !hasGit(s.top) {
		return s, err
	}
	out, err := gitOut(s.top, "ls-files", "-t", "-s", "-z", "--full-name")
	if err != nil {
		return nil, fmt.Errorf("git can't list its files: %w", err)
	}
	var list []blob
	var ask strings.Builder
	for _, l := range strings.Split(out, "\x00") {
		head, name, ok := strings.Cut(l, "\t")
		if f := strings.Fields(head); ok && len(f) == 4 && f[0] == "S" && f[1] != "160000" && s.files[name] == "" && s.links[name] == "" && fullHash(f[2]) && filepath.IsLocal(filepath.FromSlash(name)) {
			list = append(list, blob{mode: f[1], hash: f[2], name: name})
			ask.WriteString(f[2] + "\n")
		}
	}
	if list == nil {
		return s, nil
	}
	env, err := safeGit(os.Environ(), s.top, false)
	if err != nil {
		return nil, err
	}
	out, err = feedGit(env, s.top, strings.NewReader(ask.String()), "cat-file", "--batch-check=%(objectsize)")
	sizes := strings.Fields(out)
	if err != nil || len(sizes) != len(list) {
		return nil, errors.New("this is a sparse checkout, and git doesn't have the files here that it leaves out")
	}
	total := int64(0)
	for i := range list {
		if list[i].size, err = strconv.ParseInt(sizes[i], 10, 64); err != nil {
			return nil, errors.New("this is a sparse checkout, and git doesn't have the files here that it leaves out")
		}
		if total += list[i].size; total > copyLimit {
			return nil, fmt.Errorf("the files that the sparse checkout leaves out have more than %d MB to copy", copyLimit>>20)
		}
	}
	s.notes = append(s.notes, fmt.Sprintf("this is a sparse checkout. %s that it leaves out are taken as git has them", count(len(list), "file", "files")))
	at, err := commitOf(s.top, "HEAD")
	if err != nil {
		return nil, err
	}
	return s, s.take(list, "the index", at)
}

var largeFile = regexp.MustCompile(`^version https://git-lfs\.github\.com/spec/v1\n(?s:.*)oid sha256:([0-9a-f]{64})\n`)
var expandedID = regexp.MustCompile(`\$Id: [^$\n]*\$`)

// sameForm gives the files of a commit the form that a checkout gave those of the working tree: the ends of lines, the encoding, $Id$ and large
// files. Else each of them would look changed. git works out which are the same, and starts no filter that the repository names.
func sameForm(base, tree *snapshot) (warn []string, err error) {
	read := func(s *snapshot, name string) []byte {
		b, _ := os.ReadFile(filepath.Join(s.base, filepath.FromSlash(name)))
		return b
	}
	put := func(s *snapshot, name string, b []byte) error {
		p := filepath.Join(s.base, filepath.FromSlash(name))
		i, err := os.Stat(p)
		if err != nil {
			return err
		}
		s.files[name] = hash(b)
		return errors.Join(os.WriteFile(p, b, 0o600), os.Chtimes(p, i.ModTime(), i.ModTime())) // it is there, so its mode stays, and its time has to
	}
	if on, err := gitOut(tree.top, "config", "--type=bool", "--get", "core.fileMode"); err == nil && strings.TrimSpace(on) == "false" {
		for name := range base.files {
			if i, err := os.Stat(filepath.Join(tree.base, filepath.FromSlash(name))); err == nil && tree.files[name] != "" {
				if err := os.Chmod(filepath.Join(base.base, filepath.FromSlash(name)), i.Mode().Perm()); err != nil {
					return nil, err
				}
			}
		}
	}
	var names []string
	for _, name := range slices.Sorted(maps.Keys(base.files)) {
		if base.stored[name] != "" && tree.files[name] != "" && tree.stored[name] == "" && base.files[name] != tree.files[name] && !strings.ContainsAny(name, "\n\"") {
			names = append(names, name)
		}
	}
	if names == nil {
		return nil, nil
	}
	env, err := safeGit(os.Environ(), tree.top, true)
	if err != nil {
		return nil, err
	}
	ask := func(in string, args ...string) (string, error) {
		return feedGit(env, tree.top, strings.NewReader(in), args...)
	}
	said, err := ask(strings.Join(names, "\n")+"\n", "hash-object", "--stdin-paths")
	sums := strings.Fields(said)
	if err != nil || len(sums) != len(names) {
		return []string{"git can't tell which files are only written in another way, such as with other ends of lines. So such a file can look changed."}, nil
	}
	var left []string
	for i, name := range names {
		if sums[i] == base.stored[name] {
			if err := put(base, name, read(tree, name)); err != nil {
				return nil, err
			}
			continue
		}
		left = append(left, name)
	}
	if left == nil {
		return nil, nil
	}
	said, err = ask(strings.Join(left, "\x00")+"\x00", "check-attr", "-z", "--stdin", "text", "eol", "crlf", "ident", "working-tree-encoding")
	if err != nil {
		return nil, fmt.Errorf("git check-attr: %w", err)
	}
	is := map[string]string{} // by name and attribute
	for f := strings.Split(said, "\x00"); len(f) >= 3; f = f[3:] {
		is[f[0]+"\x00"+f[1]] = f[2]
	}
	auto, _ := gitOut(tree.top, "config", "--get", "core.autocrlf")
	auto = strings.ToLower(strings.TrimSpace(auto))
	var large, coded []string
	for _, name := range left {
		attr := func(n string) string {
			if v := is[name+"\x00"+n]; v != "unspecified" {
				return v
			}
			return ""
		}
		old, now := read(base, name), read(tree, name)
		if m := largeFile.FindSubmatch(old); m != nil && len(old) < 2000 && !largeFile.Match(now) {
			if string(m[1][:32]) == tree.files[name] {
				err = put(base, name, now)
			} else {
				large = append(large, name)
			}
			if err != nil {
				return nil, err
			}
			continue
		}
		if e := attr("working-tree-encoding"); e != "" && e != "unset" {
			coded = append(coded, name)
			continue
		}
		if attr("ident") == "set" {
			if x := expandedID.ReplaceAll(now, []byte("$$Id$$")); !bytes.Equal(x, now) {
				if now = x; put(tree, name, now) != nil {
					return nil, fmt.Errorf("%s can't be written", oneLine(name))
				}
			}
		}
		text := attr("text")
		turns := text != "unset" && (text != "" || attr("eol") != "" || attr("crlf") == "set" || auto != "" && auto != "false")
		if turns && lineEnds(now) == "crlf" && lineEnds(old) == "lf" {
			if err := put(base, name, bytes.ReplaceAll(old, []byte("\n"), []byte("\r\n"))); err != nil {
				return nil, err
			}
		}
	}
	if large != nil {
		warn = append(warn, "git keeps "+listed(large)+" somewhere else, as with LFS, and has only where it is. So the tests at the base read that in its place, and what differs can come from it.")
	}
	if coded != nil {
		warn = append(warn, listed(coded)+" changed and has another encoding in the working tree than in git. The base has it as git does, so what differs can come from that.")
	}
	return warn, nil
}

// lineEnds is how the lines of a text end: lf, crlf, or nothing if it has both, neither, or isn't text.
func lineEnds(b []byte) string {
	n, r := bytes.Count(b, []byte("\n")), bytes.Count(b, []byte("\r\n"))
	switch {
	case n == 0 || bytes.IndexByte(b, 0) >= 0 || r > 0 && r < n:
		return ""
	case r == n:
		return "crlf"
	}
	return "lf"
}

// runs tells whether a file of the copy can be run as a program.
func (s *snapshot) runs(name string) bool {
	i, err := os.Stat(filepath.Join(s.base, filepath.FromSlash(name)))
	return err == nil && i.Mode()&0o100 != 0
}
