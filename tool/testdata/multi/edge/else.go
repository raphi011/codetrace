package edge

func Else(n int) string {
	if n == 0 {
		return "none"
	} else if m := one(n); m == 1 {
		return "one"
	} else if m == 2 {
		return "two"
	}
	return "many"
}

// Leave starts work that outlives the test.
func Leave() {
	started := make(chan bool)
	go wait(started)
	<-started
}

func wait(started chan bool) {
	started <- true
	select {}
}
