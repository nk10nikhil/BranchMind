//go:build linux || darwin

package local

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

const disposableID = "7c97f885-bace-4beb-a2b1-b70d03c89110"

func fixtureRecord(t *testing.T) (*os.Root, RetentionRecord, time.Time) {
	t.Helper()
	t.Setenv("BM_ENV", "local")
	// All files and links in this suite live in the temporary fixture.
	base := filepath.Join(t.TempDir(), "reports")
	dir := filepath.Join(base, disposableID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	store := func(name, content string) Fingerprint {
		data := []byte(content)
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		return Fingerprint{Size: int64(len(data)), Sum: sha256.Sum256(data)}
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	return root, RetentionRecord{ID: disposableID, ExpiresAt: now, JSON: store("run.json", `{"fixture":"owned"}`), JUnit: store("junit.xml", "<testsuite/>"), HTML: store("report.html", "<h1>Fixture</h1>")}, now
}

func TestExpireReport(t *testing.T) {
	for _, mode := range []string{"all", "interrupted", "json only", "empty"} {
		t.Run(mode, func(t *testing.T) {
			root, item, now := fixtureRecord(t)
			names := []string{"report.html", "junit.xml", "run.json"}
			missing := map[string]int{"all": 0, "interrupted": 1, "json only": 2, "empty": 3}[mode]
			for _, name := range names[:missing] {
				if err := root.Remove(item.ID + "/" + name); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "json only" {
				item.HTML = Fingerprint{}
				item.JUnit = Fingerprint{}
			}
			if err := root.WriteFile("neighbor", []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			n, err := ExpireReport(t.Context(), root, now, item)
			if err != nil || n != 3-missing {
				t.Fatal(n, err)
			}
			if _, err := root.Lstat(item.ID); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("directory remains", err)
			}
			if n, err := ExpireReport(t.Context(), root, now, item); err != nil || n != 0 {
				t.Fatal("repeat cleanup", n, err)
			}
			if b, err := root.ReadFile("neighbor"); err != nil || string(b) != "keep" {
				t.Fatal("neighbor changed", err)
			}
		})
	}
}

func TestExpireReportRefusals(t *testing.T) {
	for _, mode := range []string{
		"early", "no expiry", "no clock", "hosted", "cancelled", "path", "wrong UUID",
		"wrong bytes", "missing digest", "oversize", "orphaned sidecars",
		"unknown file", "forked directory", "metadata absent", "linked report",
		"linked root", "linked directory", "hardlink", "fifo", "shared file",
		"shared directory", "shared root", "unreadable file", "changed JSON", "changed HTML",
	} {
		t.Run(mode, func(t *testing.T) {
			root, item, now := fixtureRecord(t)
			base := root.Name()
			dir := filepath.Join(base, item.ID)
			html := filepath.Join(dir, "report.html")
			payload := filepath.Join(dir, "run.json")
			ctx := t.Context()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "early":
				now = now.Add(-time.Nanosecond)
			case "no expiry":
				item.ExpiresAt = time.Time{}
			case "no clock":
				now = time.Time{}
			case "hosted":
				t.Setenv("BM_ENV", "production")
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "path":
				item.ID = "../" + item.ID
			case "wrong UUID":
				item.ID = "------------------------------------"
			case "wrong bytes":
				item.JSON.Size++
			case "missing digest":
				item.JSON.Sum = [32]byte{}
			case "oversize":
				item.JSON.Size = (2 << 20) + 1
			case "orphaned sidecars":
				must(os.Remove(payload))
			case "unknown file":
				must(os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("keep"), 0600))
			case "forked directory":
				must(os.Mkdir(filepath.Join(dir, "export"), 0700))
			case "metadata absent":
				item.JUnit = Fingerprint{}
			case "linked report":
				target := filepath.Join(base, "outside")
				must(os.Rename(payload, target))
				must(os.Symlink("../outside", payload))
			case "linked root":
				name := filepath.Join(filepath.Dir(base), "link")
				must(os.Symlink(base, name))
				alias, err := os.OpenRoot(name)
				must(err)
				defer alias.Close()
				root = alias
			case "linked directory":
				must(os.Rename(dir, dir+"-real"))
				must(os.Symlink(item.ID+"-real", dir))
			case "hardlink":
				must(os.Link(payload, filepath.Join(base, "outside")))
			case "fifo":
				must(os.Remove(payload))
				must(syscall.Mkfifo(payload, 0600))
			case "shared file":
				must(os.Chmod(payload, 0644))
			case "shared directory":
				must(os.Chmod(dir, 0755))
			case "shared root":
				must(os.Chmod(base, 0755))
			case "unreadable file":
				must(os.Chmod(payload, 0))
			case "changed JSON":
				must(os.WriteFile(payload, []byte(`{"fixture":"other"}`), 0600))
			case "changed HTML":
				must(os.WriteFile(html, []byte("<h1>Changed</h1>"), 0600))
			}
			before, err := os.ReadDir(dir)
			must(err)
			n, err := ExpireReport(ctx, root, now, item)
			if n != 0 || err == nil {
				t.Fatal("unsafe deletion accepted", n, err)
			}
			if mode == "cancelled" && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation lost", err)
			}
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				t.Fatal("leaked report path")
			}
			for _, entry := range before {
				if _, err := os.Lstat(filepath.Join(dir, entry.Name())); err != nil {
					t.Fatal("partial cleanup", err)
				}
			}
		})
	}
}

func TestExpirationRecovery(t *testing.T) {
	for _, mode := range []string{"before first unlink", "after unlink", "directory unreadable"} {
		t.Run(mode, func(t *testing.T) {
			root, item, now := fixtureRecord(t)
			dir := filepath.Join(root.Name(), item.ID)
			expected := 0
			perm := os.FileMode(0500)
			switch mode {
			case "after unlink":
				dir = root.Name()
				expected = 3
			case "directory unreadable":
				perm = 0
			}
			if err := os.Chmod(dir, perm); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(dir, 0700)
			n, err := ExpireReport(t.Context(), root, now, item)
			if n != expected || !errors.Is(err, ErrRetentionIO) {
				t.Fatal("lost partial progress", n, err)
			}
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			n, err = ExpireReport(t.Context(), root, now, item)
			if n != 3-expected || err != nil {
				t.Fatal("recovery", n, err)
			}
			if _, err := root.Lstat(item.ID); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("directory remains", err)
			}
		})
	}
}

// Even identical bytes must not authorize a different file if an entry is
// replaced between the initial metadata check and the descriptor open.
func TestExpirationRejectsReplacedFile(t *testing.T) {
	root, item, _ := fixtureRecord(t)
	name := item.ID + "/run.json"
	old, err := root.Lstat(name)
	if err != nil {
		t.Fatal(err)
	}
	b, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err = root.Rename(name, "original"); err != nil {
		t.Fatal(err)
	}
	if err = root.WriteFile(name, b, 0600); err != nil {
		t.Fatal(err)
	}
	if item.JSON.verify(root, name, old) {
		t.Fatal("replacement accepted")
	}
}
