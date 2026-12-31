// Package ledger is left out of the recording.
package ledger

type Entry struct{ State string }

func Close(e *Entry, then func(string)) {
	e.State = "closed"
	then("booked")
}

func Fill(n *int, to int) { *n = to }
func Do(f func())         { f() }
