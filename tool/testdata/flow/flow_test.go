package flow

import "testing"

func TestPay(t *testing.T) {
	b := Open()
	if got := b.Pay(ID{1, 2, 15: 255}, 30); got != 1 {
		t.Fatal(got)
	}
	b.Close()
}
