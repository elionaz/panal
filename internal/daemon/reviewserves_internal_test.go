package daemon

import (
	"testing"

	"github.com/elionaz/panal/internal/protocol"
)

// A fixer's round keeps whom it works for, round after round.
func TestReviewServes(t *testing.T) {
	r1 := protocol.Review{Author: "alice", Fixer: "fx"}
	for _, c := range []struct {
		latest protocol.Review
		author string
		want   string
	}{
		{r1, "fx", "alice"}, // round 2: the fixer pushed
		{protocol.Review{Author: "fx", Serves: "alice"}, "fx", "alice"}, // round 3
		{protocol.Review{Author: "", Fixer: "fx"}, "fx", ""},            // nobody worked on it before
		{r1, "bob", ""}, // someone else took it
		{r1, "", ""},
		{protocol.Review{Author: "fx", Fixer: "fx"}, "fx", ""}, // never itself
	} {
		if got := serves(c.latest, c.author); got != c.want {
			t.Errorf("serves(%+v, %q) = %q, want %q", c.latest, c.author, got, c.want)
		}
	}
}
