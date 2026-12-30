package truth

import (
	"runtime"
	"testing"
	"time"
)

func TestA(t *testing.T) {
	before := runtime.NumGoroutine()
	allA()
	for runtime.NumGoroutine() > before { // a call that is still open when the process ends is unknown, not over
		time.Sleep(time.Millisecond)
	}
}
func TestFatal(t *testing.T)    { callsFatal(t) }
func TestExit(t *testing.T)     { callsExits() }
func TestSlow(t *testing.T)     { callsSleeps() }
func TestUncaught(t *testing.T) { callsUncaught() }
