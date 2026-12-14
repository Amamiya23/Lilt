package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

const diff = `diff --git a/file.go b/file.go
index 1111111..2222222 100644
--- a/file.go
+++ b/file.go
@@ -2,3 +2,3 @@
 before
-old
+new
 after
`

// A reverse check alone misses edits outside the hunk and unrelated files.
func TestDriftOutsidePatch(t *testing.T) {
	t.Chdir(t.TempDir())
	dir := "vendor/" + mygo
	writeFile(t, "sample.patch", diff)
	writeFile(t, "clean/file.go", "keep\nbefore\nnew\nafter\nend\n")
	writeFile(t, dir+"/file.go", "edit\nbefore\nnew\nafter\nend\n")
	writeFile(t, "clean/assets/missing.txt", "embed")
	writeFile(t, dir+"/extra.test", "binary")
	if err := (patch{name: "sample.patch"}).git(".", mygo, "--reverse", "--check"); err != nil {
		t.Fatal(err)
	}
	_, err := compareTrees("clean", dir)
	for _, name := range []string{"file.go", "missing.txt", "extra.test"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("missed drift in %s: %v", name, err)
		}
	}
}

// Only text line endings may differ, never other whitespace or binary data.
func TestLineEndings(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(a, "text"), "a\nb\n")
	writeFile(t, filepath.Join(b, "text"), "a\r\nb\r\n")
	if eol, err := compareTrees(a, b); err != nil || !slices.Equal(eol, []string{"text"}) {
		t.Fatalf("CRLF: %v, %v", eol, err)
	}
	writeFile(t, filepath.Join(b, "text"), "a \r\nb\r\n")
	writeFile(t, filepath.Join(a, "binary"), "\x00\n")
	writeFile(t, filepath.Join(b, "binary"), "\x00\r\n")
	if _, err := compareTrees(a, b); err == nil || !strings.Contains(err.Error(), "binary") || !strings.Contains(err.Error(), "text") {
		t.Fatalf("missed content differences: %v", err)
	}
}

// Unrecognized, stale and overlapping patches must fail before rebuilding vendor.
func TestPatchInventory(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"unknown.patch", "mygo-v1.0.1-old.patch", "mygo-v1.0.0-duplicate.patch", "subdir/extra.patch"} {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "mygo-v1.0.0-a.patch"), diff)
		writeFile(t, filepath.Join(dir, name), diff)
		mods := []module{{path: mygo, version: "v1.0.0"}}
		if err := loadPatches(dir, mods); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("expected rejection of %s, got %v", name, err)
		}
	}
}

// Git accepts shifted hunks and outdated blob IDs even though the patch needs refreshing.
func TestStaleMetadata(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "sample.patch", diff)
	writeFile(t, "vendor/"+mygo+"/file.go", "added\nkeep\nbefore\nold\nafter\nend\n")
	err := (patch{name: "sample.patch"}).git(".", mygo, "--check")
	if err == nil || !strings.Contains(err.Error(), "offset") {
		t.Fatalf("expected an offset, got %v", err)
	}
	writeFile(t, "hello", "hello\n")
	if err := checkBlob("hello", "ce01362"); err != nil {
		t.Fatal(err)
	}
	if err := checkBlob("hello", "abcdef0"); err == nil {
		t.Fatal("accepted a stale blob ID")
	}
}

// An unrelated module at the requested version cannot satisfy the lock.
func TestVendorVersion(t *testing.T) {
	root := t.TempDir()
	mods := []module{{path: mygo, version: "v1.0.0"}}
	for _, version := range []string{"v1.0.0", "v1.0.0-beta.12", "v1.0.0 => ../local"} {
		writeFile(t, filepath.Join(root, "vendor/modules.txt"), "# "+flac+" v1.0.0\r\n# "+mygo+" "+version+"\r\n")
		if err := checkVersions(root, mods); (err == nil) != (version == "v1.0.0") {
			t.Errorf("version %s: %v", version, err)
		}
	}
}
