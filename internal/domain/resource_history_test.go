package domain

import (
	"testing"
	"time"
)

// Samples must return a defensive copy: mutating the returned slice (as a
// renderer might, e.g. normalizing in place) can never corrupt the ring.
func TestResourceRingSamplesIsDefensiveCopy(t *testing.T) {
	r := NewResourceRing(4)
	for i := range 3 { // pre-wrap path
		r.Add(ResourceSample{Time: time.Unix(int64(i), 0), CPU: float64(i)})
	}
	s := r.Samples()
	s[0].CPU = 999
	if got := r.Samples()[0].CPU; got != 0 {
		t.Fatalf("pre-wrap aliasing: ring CPU = %v, want 0", got)
	}

	for i := range 6 { // push past cap -> wrapped path
		r.Add(ResourceSample{Time: time.Unix(int64(10+i), 0), CPU: float64(i)})
	}
	s = r.Samples()
	s[1].CPU = 999
	after := r.Samples()
	if len(after) != 4 {
		t.Fatalf("len = %d, want cap 4", len(after))
	}
	if after[1].CPU == 999 {
		t.Fatal("wrapped aliasing: mutation leaked into the ring")
	}
	want := []float64{2, 3, 4, 5} // oldest first after wrap
	for i, w := range want {
		if after[i].CPU != w {
			t.Errorf("after[%d].CPU = %v, want %v", i, after[i].CPU, w)
		}
	}
}
