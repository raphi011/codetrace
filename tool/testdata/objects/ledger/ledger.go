// Package ledger is left out of the recording.
package ledger

type Entry struct{ State string }

func Close(e *Entry, then func(string)) {
	e.State = "closed"
	then("booked")
}
