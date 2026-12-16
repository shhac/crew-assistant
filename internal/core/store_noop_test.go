package core

import "testing"

// The loop looks at the work every few seconds; a look that changes nothing
// must not rewrite the whole state, and one that changes something must.
func TestAnUpdateThatChangesNothingLeavesStateUnwritten(t *testing.T) {
	s, _ := fixture(t)
	p := newProject(t, s)
	queueAll(t, s, p, "A")
	claimed(t, s)
	before := stateVersion(t, s)
	for range 3 {
		if got := claimed(t, s); len(got) != 0 {
			t.Fatalf("an idle look claimed %v", got)
		}
	}
	if after := stateVersion(t, s); after != before {
		t.Fatalf("idle looks rewrote state %d times", after-before)
	}
	queueAll(t, s, p, "B")
	if after := stateVersion(t, s); after == before {
		t.Fatal("a change was not written")
	}
}
