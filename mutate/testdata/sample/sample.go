package sample

type T struct {
	n   int
	mut flags
}

type flags uint

func (f flags) Has(x flags) bool { return f&x != 0 }

func (t *T) String() string {
	if t.n > 0 {
		return "positive"
	}
	return "other"
}

func Step(t *T, a, b int) int {
	if t.mut.Has(1) {
		t.n = -1
		return -1
	}
	if a < b && b != 0 {
		t.n++
	}
	t.n = a + 1
	switch {
	case a >= b:
		t.n -= 2
	}
	return t.n
}

// Commit mixes a bug-zoo switch with real logic, as the Figure 8 rule does:
// the condition must still be mutated. Pure switches keep their else branch.
func Commit(t *T, term, cur int) bool {
	if term != cur && !t.mut.Has(2) {
		return false
	}
	if t.mut.Has(4) {
		t.n = 0
	} else {
		t.n++
	}
	return true
}
