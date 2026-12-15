package storefront

import "testing"

// Every listed server message is in the sentence form shopMessage and
// customerErrorText look up, and listed once.
func TestServerMessages_SentenceForm(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range serverMessages {
		if tidyMessage(m) != m {
			t.Errorf("%q is not in sentence form (want %q)", m, tidyMessage(m))
		}
		if seen[m] {
			t.Errorf("%q listed twice", m)
		}
		seen[m] = true
	}
}
