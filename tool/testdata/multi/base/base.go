// Package base runs code before any test does.
package base

var Table = build()

func build() int { return 1 }

func Add(a int) int {
	return a + Table
}
