package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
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

// bothEnds finds what to compare. The base is where the head left the main branch, or the commit that was named.
func bothEnds(dir, base, head string, own []string) (b, h Side, err error) {
	at, err := commitOf(dir, "HEAD")
	if err != nil {
		return b, h, fmt.Errorf("%s has no git repository with a commit, so there is nothing to compare with", dir)
	}
	top, err := topOf(dir, "")
	if err != nil {
		return b, h, err
	}
	if head == "" {
		if h = (Side{Name: "HEAD", Commit: at}); status(top, own) != nil {
			h.Name, h.Tree = "the working tree", true
		}
	} else {
		h.Name = head
		if h.Commit, err = commitOf(dir, head); err != nil {
			return b, h, err
		}
	}
	h.Subject = subjectOf(dir, h.Commit)
	meet := func(ref string) (string, bool) {
		c, err := commitOf(dir, ref)
		if err != nil {
			return "", false
		}
		s, err := gitOut(dir, "merge-base", h.Commit, c)
		s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
		return s, err == nil && fullHash(s)
	}
	if base != "" {
		c, err := commitOf(dir, base)
		if err != nil {
			return b, h, err
		}
		b.Name = base
		if m, ok := meet(base); ok && m != c {
			b.Name, c = "where "+h.Name+" left "+base, m
		}
		b.Commit = c
	} else {
		var refs []string
		if s, err := gitOut(dir, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil && strings.HasPrefix(s, "refs/remotes/") {
			refs = append(refs, strings.TrimSpace(s))
		}
		refs = append(refs, "refs/remotes/origin/main", "refs/remotes/origin/master", "refs/heads/main", "refs/heads/master")
		here, _ := gitOut(dir, "symbolic-ref", "--quiet", "HEAD")
		nearest := -1
		for i, r := range refs {
			if slices.Contains(refs[:i], r) || r == strings.TrimSpace(here) && (head == "" || h.Commit == at) || "refs/heads/"+head == r {
				continue // it is what is compared
			}
			c, ok := meet(r)
			if !ok {
				continue
			}
			s, err := gitOut(dir, "rev-list", "--count", c+".."+h.Commit, "--")
			if n, no := strconv.Atoi(strings.TrimSpace(s)); err == nil && no == nil && (nearest < 0 || n < nearest) {
				nearest, b.Commit = n, c
				b.Name = "where " + h.Name + " left " + strings.TrimPrefix(strings.TrimPrefix(r, "refs/heads/"), "refs/remotes/")
			}
		}
		if nearest < 0 && h.Tree {
			b.Name, b.Commit = "HEAD", at
		} else if nearest < 0 {
			return b, h, errors.New("there is no main branch to compare with. Name a commit with -base")
		}
	}
	if b.Commit == h.Commit && h.Tree {
		b.Name = "HEAD"
	} else if b.Commit == h.Commit {
		return b, h, fmt.Errorf("%s and the base are the same commit, %s, so nothing changed. Name another one with -base or -head", h.Name, b.Commit[:10])
	}
	b.Subject = subjectOf(dir, b.Commit)
	return b, h, nil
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
	type blob struct {
		mode, hash, name string
		size             int64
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
	to, err := os.OpenRoot(s.base)
	if err != nil {
		return nil, nil, err
	}
	defer to.Close()
	// All of a commit gets its time, so that a test which asks for that of a file only has to run again for another commit.
	said, err := gitOut(top, "log", "-1", "--no-show-signature", "--format=%ct", commit, "--")
	if err != nil {
		return nil, nil, err
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(said), 10, 64)
	if err != nil {
		return nil, nil, fmt.Errorf("git doesn't tell the time of %s", commit[:10])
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
		env, err := safeGit(os.Environ(), top, false)
		if err != nil {
			return nil, nil, err
		}
		said, err := feedGit(env, top, strings.NewReader(ask.String()), "cat-file", "--batch")
		if err != nil {
			return nil, nil, fmt.Errorf("git can't read the files of %s: %w", commit[:10], err)
		}
		for _, b := range list[:n] {
			head := fmt.Sprintf("%s blob %d\n", b.hash, b.size)
			if !strings.HasPrefix(said, head) || int64(len(said)) < int64(len(head))+b.size+1 {
				return nil, nil, fmt.Errorf("git doesn't have %s in %s here", oneLine(b.name), commit[:10])
			}
			data := said[len(head) : int64(len(head))+b.size]
			said = said[int64(len(head))+b.size+1:]
			name := filepath.FromSlash(b.name)
			if err := to.MkdirAll(filepath.Dir(name), 0o700); err != nil {
				return nil, nil, err
			}
			if b.mode == "120000" {
				links[b.name] = data
				continue
			}
			mode := os.FileMode(0o600)
			if b.mode == "100755" {
				mode = 0o700
			}
			w, err := to.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return nil, nil, err
			}
			_, err = io.WriteString(w, data)
			if err = errors.Join(err, w.Close(), to.Chtimes(name, made, made)); err != nil {
				return nil, nil, err
			}
			s.files[b.name] = hash([]byte(data))
		}
		list = list[n:]
	}
	if err := s.link(to, links); err != nil {
		return nil, nil, err
	}
	asked, err := s.asked(with)
	if err != nil {
		return nil, nil, err
	}
	return s, subs, s.lay(append(more, asked...))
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
