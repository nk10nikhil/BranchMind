package local

import (
	"bytes"
	"crypto/sha256"
	"io"
	"os"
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
