package calcgo

import "testing"

func TestClampInteriorAndOverflow(t *testing.T) {
	if got := Clamp(5, 0, 10); got != 5 {
		t.Fatalf("got %d, want 5", got)
	}
	if got := Clamp(-3, 0, 10); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
	if got := Clamp(15, 0, 10); got != 10 {
		t.Fatalf("got %d, want 10", got)
	}
}
