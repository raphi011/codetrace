package more

import (
	"runtime"
	"testing"
	"time"
)

func TestMore(t *testing.T) {
	before := runtime.NumGoroutine()
	all()
	for runtime.NumGoroutine() > before { // a call that is still open when the process ends is unknown, not over
		time.Sleep(time.Millisecond)
	}
}
