package ledger

import (
	"net"
	"slices"
	"testing"
)

// The way Android needs finds the same networks as net.Interfaces does where that works.
func TestIoctlNetsMatchInterfaces(t *testing.T) {
	list := func(f func() ([]*net.IPNet, error)) []string {
		found, err := f()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, n := range found {
			out = append(out, n.String())
		}
		slices.Sort(out)
		return out
	}
	want, got := list(interfaceNets), list(ioctlNets)
	if len(want) == 0 {
		t.Skip("this machine has no network to broadcast on")
	}
	if !slices.Equal(got, want) {
		t.Errorf("ioctlNets found %v, interfaceNets %v", got, want)
	}
}
