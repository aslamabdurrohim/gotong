package hub

import "testing"

func TestFanOutAndDrop(t *testing.T) {
	var h Hub
	a, cancelA := h.Subscribe()
	b, _ := h.Subscribe()
	h.Emit("x", 1)
	if (<-a).Name != "x" || (<-b).Data != 1 {
		t.Fatal("both subscribers get the event")
	}
	cancelA()
	cancelA() // twice is fine
	if _, ok := <-a; ok {
		t.Fatal("a is closed after cancel")
	}
	for i := 0; i < Buffer+1; i++ { // b never reads: dropped
		h.Emit("y", i)
	}
	if h.Count() != 0 {
		t.Fatalf("slow subscriber kept, count=%d", h.Count())
	}
}
