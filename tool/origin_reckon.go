package main

import (
	"math/big"
	"strconv"
	"strings"
)

// Where an operator and all that it is applied to are known, the result is too. If the recorded one is another, then what
// was found for one of the operands is wrong, whatever the source says.

// calculate gives what an operator makes of plain values, as Ex.Op names it, or nothing if that can't be told.
func calculate(op string, xs []string) string {
	kind, op, _ := strings.Cut(op, " ")
	if len(xs) == 0 || len(xs) > 2 {
		return ""
	}
	a, b := xs[0], xs[len(xs)-1]
	if a == "" || b == "" {
		return ""
	}
	truth := func(v bool) string { return strconv.FormatBool(v) }
	order := func(c int) string {
		switch op {
		case "==":
			return truth(c == 0)
		case "!=":
			return truth(c != 0)
		case "<":
			return truth(c < 0)
		case "<=":
			return truth(c <= 0)
		case ">":
			return truth(c > 0)
		case ">=":
			return truth(c >= 0)
		}
		return ""
	}
	switch kind {
	case "bool":
		x, e1 := strconv.ParseBool(a)
		y, e2 := strconv.ParseBool(b)
		if e1 != nil || e2 != nil {
			return ""
		}
		switch op {
		case "!":
			return truth(!x)
		case "&&":
			return truth(x && y)
		case "||":
			return truth(x || y)
		case "==":
			return truth(x == y)
		case "!=":
			return truth(x != y)
		}
	case "text":
		x, e1 := strconv.Unquote(a)
		y, e2 := strconv.Unquote(b)
		if e1 != nil || e2 != nil || !whole(a) || !whole(b) {
			return ""
		}
		if op == "+" {
			return strconv.Quote(x + y)
		}
		return order(strings.Compare(x, y))
	case "int", "whole":
		x, ok1 := new(big.Int).SetString(a, 10)
		y, ok2 := new(big.Int).SetString(b, 10)
		if !ok1 || !ok2 {
			return ""
		}
		z := new(big.Int)
		if len(xs) == 1 {
			switch op {
			case "-":
				return z.Neg(x).String()
			case "^":
				return z.Not(x).String()
			case "+":
				return a
			}
			return ""
		}
		switch op {
		case "+":
			z.Add(x, y)
		case "-":
			z.Sub(x, y)
		case "*":
			z.Mul(x, y)
		case "&":
			z.And(x, y)
		case "|":
			z.Or(x, y)
		case "^":
			z.Xor(x, y)
		case "&^":
			z.AndNot(x, y)
		case "/", "%":
			if y.Sign() == 0 {
				return ""
			} else if op == "/" {
				z.Quo(x, y)
			} else {
				z.Rem(x, y)
			}
		case "<<", ">>":
			if y.Sign() < 0 || y.Cmp(big.NewInt(64)) > 0 {
				return ""
			} else if op == "<<" {
				z.Lsh(x, uint(y.Int64()))
			} else {
				z.Rsh(x, uint(y.Int64()))
			}
		default:
			return order(x.Cmp(y))
		}
		return z.String()
	}
	return ""
}

// contradicts tells whether a recorded value can't be the one that was worked out. A number can have lost its upper bits.
func contradicts(op, is, want string) bool {
	if is == "" || want == "" || !whole(is) {
		return false
	}
	if _, err := strconv.ParseBool(want); err == nil && (want == "true" || want == "false") {
		return (is == "true" || is == "false") && is != want
	}
	if strings.HasPrefix(op, "text ") {
		x, e1 := strconv.Unquote(is)
		y, e2 := strconv.Unquote(want)
		return e1 == nil && e2 == nil && x != y
	}
	x, ok1 := new(big.Int).SetString(is, 10)
	y, ok2 := new(big.Int).SetString(want, 10)
	if !ok1 || !ok2 {
		return false
	}
	bits := uint(8)
	if strings.HasPrefix(op, "int ") {
		bits = 64
	}
	d := x.Sub(x, y)
	return d.And(d, new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), bits), big.NewInt(1))).Sign() != 0
}
