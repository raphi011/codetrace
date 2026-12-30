package kit

import "testing"

func TestKit(t *testing.T) { all() }

func TestKitSlow(t *testing.T) { slow() }

func TestKitExit(t *testing.T) { deep(1500); exits() }

func TestKitNames(t *testing.T) { names() }

func TestKitFails(t *testing.T) {
	if failing() != 2 {
		t.Fatal("1 isn't 2")
	}
}

func TestKitSpeed(t *testing.T) { busy() }
