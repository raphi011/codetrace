// Package wrap stands for a library that carries a message of the module, as connect does.
package wrap

type Request[T any] struct {
	Msg *T

	method string
}
