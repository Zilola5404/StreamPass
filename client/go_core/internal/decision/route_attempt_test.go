package decision

import "testing"

func TestAuditRouteAttempts(t *testing.T) {
	for _, tc := range []struct {
		mode Mode
		want string
	}{{ModeDirect, "D"}, {ModeRelay, "R"}, {ModeFallback, "RD"}} {
		for _, ready := range []bool{false, true} {
			got := ""
			Decision{Mode: tc.mode}.RunRoute(func(direct bool) bool {
				if direct {
					got += "D"
				} else {
					got += "R"
				}
				return ready
			})
			want := tc.want
			if ready {
				want = want[:1]
			}
			if got != want {
				t.Fatalf("%v ready=%v got %s want %s", tc.mode, ready, got, want)
			}
		}
	}
}
