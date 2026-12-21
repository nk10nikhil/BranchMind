package local

import (
	"bytes"
	"crypto/sha256"
	"io"
	"os"
	"strings"
	"testing"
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
