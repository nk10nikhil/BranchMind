package github

import (
	"strings"
	"testing"
)

func TestCheckBindsCurrentHeadAndRequiresVerifiedPreviews(t *testing.T) {
	d := Delivery{ID: "delivery", Number: 31, Installation: 44, Repository: 32, Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40), Action: "synchronize"}
	current := Current{Number: 31, Installation: 44, Repository: 32, Base: d.Base, Head: d.Head, Open: true}
	check, err := d.Result(current, "pass")
	if err != nil || check.Conclusion != "action_required" {
		t.Fatal("unverified preview passed")
	}
	current.VerifiedPreviews = true
	for verdict, want := range map[string]string{"pass": "success", "blocking": "failure", "review": "action_required", "cancelled": "cancelled", "incomplete": "action_required", "invalid": "action_required"} {
		c, err := d.Result(current, verdict)
		if err != nil || c.Conclusion != want || c.Head != d.Head || c.External != d.ID {
			t.Errorf("unexpected check for %q", verdict)
		}
	}
	for _, edit := range []func(*Current){func(c *Current) { c.Open = false }, func(c *Current) { c.Head = d.Base }, func(c *Current) { c.Base = d.Head }, func(c *Current) { c.Number++ }, func(c *Current) { c.Installation++ }, func(c *Current) { c.Repository++ }} {
		next := current
		edit(&next)
		if _, err = d.Result(next, "pass"); err == nil {
			t.Fatal("stale check accepted")
		}
	}
}
