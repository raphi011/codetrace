package main

import "strings"

// align puts two texts side by side, line by line.
func align(a, b string, isNew bool) []DiffLine {
	cutLines := func(s string) []string { return strings.Split(strings.TrimSuffix(s, "\n"), "\n") }
	x, y := cutLines(a), cutLines(b)
	if isNew {
		x = nil
	}
	head := 0
	for head < len(x) && head < len(y) && x[head] == y[head] {
		head++
	}
	tail := 0
	for tail < len(x)-head && tail < len(y)-head && x[len(x)-1-tail] == y[len(y)-1-tail] {
		tail++
	}
	p, q := x[head:len(x)-tail], y[head:len(y)-tail]
	// The longest common part, from the back. A huge change is shown as all out, all in.
	var l [][]int32
	if len(p)*len(q) < 1<<24 {
		l = make([][]int32, len(p)+1)
		for i := range l {
			l[i] = make([]int32, len(q)+1)
		}
		for i := len(p) - 1; i >= 0; i-- {
			for j := len(q) - 1; j >= 0; j-- {
				if p[i] == q[j] {
					l[i][j] = l[i+1][j+1] + 1
				} else {
					l[i][j] = max(l[i+1][j], l[i][j+1])
				}
			}
		}
	}
	var all []DiffLine
	for i := range head {
		all = append(all, DiffLine{"", i + 1, y[i]})
	}
	i, j := 0, 0
	for i < len(p) || j < len(q) {
		switch {
		case i < len(p) && j < len(q) && p[i] == q[j]:
			all = append(all, DiffLine{"", head + j + 1, q[j]})
			i++
			j++
		case i < len(p) && (j == len(q) || l == nil || l[i+1][j] >= l[i][j+1]):
			all = append(all, DiffLine{"-", head + i + 1, p[i]})
			i++
		default:
			all = append(all, DiffLine{"+", head + j + 1, q[j]})
			j++
		}
	}
	for k := len(y) - tail; k < len(y); k++ {
		all = append(all, DiffLine{"", k + 1, y[k]})
	}
	return all
}

// near keeps what changed, with three lines around it.
func near(all []DiffLine) []DiffLine {
	near := make([]bool, len(all))
	for i, d := range all {
		for k := max(0, i-3); d.Op != "" && k < min(len(all), i+4); k++ {
			near[k] = true
		}
	}
	var out []DiffLine
	for i, d := range all {
		if near[i] {
			out = append(out, d)
		}
	}
	return out
}

// moveLine follows a line through a change. Without the exact line, near is one that took its
// place: a changed line in the same spot.
func moveLine(a, b string, line int) (exact int, near []int) {
	if a == b {
		return line, nil
	}
	old, here := 0, false
	var spot []int
	for _, d := range append(align(a, b, false), DiffLine{}) {
		if d.Op == "" { // the end of a changed spot
			if here {
				return 0, spot
			}
			spot = nil
			if old++; old == line {
				return d.N, nil
			}
			continue
		}
		if d.Op == "-" {
			old++
			here = here || old == line
		} else {
			spot = append(spot, d.N)
		}
	}
	return 0, nil
}
