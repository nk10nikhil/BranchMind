package local

import (
	"bytes"
	"crypto/sha256"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

func TestBoundedRead(t *testing.T) {
	var w limited
	if _, err := io.Copy(&w, bytes.NewReader(make([]byte, 1025))); err == nil {
		t.Fatal("oversize result accepted")
	}
}
func TestEvidence(t *testing.T) {
	t.Chdir(t.TempDir())
	dir := "01234567-89ab-cdef-0123-456789abcdef"
	if err := os.MkdirAll(".branchmind/"+dir, 0700); err != nil {
		t.Fatal(err)
	}
	sample := []byte(`{"version":1}`)
	file := ".branchmind/" + dir + "/run.json"
	if err := os.WriteFile(file, sample, 0600); err != nil {
		t.Fatal(err)
	}
	data, err := ReadReport(dir)
	if err != nil || sha256.Sum256(data) != sha256.Sum256(sample) {
		t.Fatal("report read failed")
	}
	if _, err = ReadReport("../" + dir); err == nil {
		t.Fatal("invalid report ID")
	}
	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("../../other", file); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadReport(dir); err == nil {
		t.Fatal("followed report symlink")
	}
}

// This digest comes from the TypeScript comparison engine for the synthetic
// expected and actual IDs below. Cross-language drift must fail publication.
func TestConfirmedFinding(t *testing.T) {
	const signature = "d8db6a03105e972b3d4e9093495f20f05821f3bb6494b2a250e695db71060cb6"
	const base = `{"id":"city-202","label":"Delhi","status":200}`
	const head = `{"id":"city-101","label":"Dehradun","status":200}`
	const rule = `{"id":"selected-city","kind":"selectedEntityMatchesBaseline","sink":"city-selection"}`
	const trace = `{"base":[{},{"state":{"selection":` + base + `}}],"candidate":[{},{"state":{"selection":` + head + `}}]}`
	const report = `{"rule":` + rule + `,"finding":{"classification":"confirmed","diff":{"expected":` + base + `,"actual":` + head + `,"signature":"` + signature + `"},"original":` + trace + `,"minimal":` + trace + `,"attempts":[` + trace + `,` + trace + `,` + trace + `]}}`
	f, err := confirmedFinding([]byte(report))
	if err != nil || f.Signature != signature || f.ExpectedID != "city-202" || f.ActualID != "city-101" {
		t.Fatalf("invalid evidence %#v %v", f, err)
	}
	t.Run("pinned replay source", func(t *testing.T) {
		t.Chdir(t.TempDir())
		dir := "01234567-89ab-cdef-0123-456789abcdef"
		if err := os.MkdirAll(".branchmind/"+dir, 0700); err != nil {
			t.Fatal(err)
		}
		prefix := `{"version":1,"engine":"0.1.0","classification":"confirmed","dataset":"address-v1","browser":"synthetic","seed":42,"revisions":["` + strings.Repeat("a", 64) + `","` + strings.Repeat("b", 64) + `"],`
		raw := []byte(prefix + strings.ReplaceAll(report[1:], `{"state":`, `{"action":{"kind":"key","key":"Enter"},"state":`))
		sum := sha256.Sum256(raw)
		src := scheduler.Source{ID: dir, Sum: sum[:], Expires: time.Now().Add(time.Minute)}
		lease := scheduler.Lease{Source: &src, Seed: 42, Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40)}
		file := ".branchmind/" + dir + "/run.json"
		if err := os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
		plan, err := replayFrom(lease)
		if err != nil || plan.Signature != signature || len(plan.Steps) != 1 || string(plan.Steps[0]) != `{"kind":"key","key":"Enter"}` {
			t.Fatalf("invalid replay %v %v", plan, err)
		}
		lease.Scope = "selection-v1"
		if _, err = replayFrom(lease); err == nil {
			t.Fatal("replay consumed a different exploration scope")
		}
		lease.Scope = ""
		lease.Seed = 41
		if _, err = replayFrom(lease); err == nil {
			t.Fatal("wrong seed accepted")
		}
		lease.Seed = 42
		src.Expires = time.Now().Add(-time.Minute)
		if _, err = replayFrom(lease); err == nil {
			t.Fatal("expired source accepted")
		}
		src.Expires = time.Now().Add(time.Minute)
		if err = os.WriteFile(file, append(raw, ' '), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = replayFrom(lease); err == nil {
			t.Fatal("changed checksum accepted")
		}
	})
	for name, invalid := range map[string]string{
		"wrong rule":          strings.Replace(report, "selected-city", "other", 1),
		"flaky":               strings.Replace(report, "confirmed", "flaky", 1),
		"wrong signature":     strings.Replace(report, signature, strings.Repeat("0", 64), 1),
		"bad status":          strings.Replace(report, "200", "500", 1),
		"wrong candidate":     strings.Replace(report, head, base, 1),
		"failed confirmation": strings.Replace(report, trace+"]", strings.Replace(trace, head, base, 1)+"]", 1),
		"changed baseline":    strings.Replace(report, trace+"]", strings.Replace(trace, "[{}", "[{\"step\":2}", 1)+"]", 1),
		"wrong count":         strings.Replace(report, trace+","+trace, trace, 1),
		"oversize label":      strings.ReplaceAll(report, "Delhi", strings.Repeat("x", 100)),
		"unsafe label":        strings.ReplaceAll(report, "Delhi", "<i>Delhi</i>"),
		"empty":               "{}",
	} {
		if _, err := confirmedFinding([]byte(invalid)); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestInterruptedScratch(t *testing.T) {
	parent := t.TempDir()
	scratch, err := os.MkdirTemp(parent, "bm-browser-")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- removeScratch(scratch, true) }()
	// Simulate Chromium writing a late profile after its driver disappears.
	deadline := time.After(500 * time.Millisecond)
	for {
		if _, err := os.Lstat(scratch); os.IsNotExist(err) {
			break
		}
		select {
		case <-deadline:
			t.Fatal("initial cleanup did not run")
		case <-time.After(time.Millisecond):
		}
	}
	if err = os.MkdirAll(scratch+"/profile/Default", 0700); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(scratch); !os.IsNotExist(err) {
		t.Fatal("late profile survived cleanup")
	}
}
