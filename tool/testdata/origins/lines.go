package origins

// Several statements on a line, which gofmt would part.

func SameLine(a, b int) int {
	x := a; if b > 0 { x := b; _ = x }; x = x + 1
	return x
}

func OneLiner(a, b int) int {
	x, y := a, b; x = y; y = a
	return x
}

func Same2(a, b int) int {
	m := map[string]int{}
	m["x"] = a; func() { m["x"] = b }()
	return m["x"]
}
