// Command vendor-patches checks or rebuilds Lilt's patched dependencies.
package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	mygo = "github.com/egoist/mygo"
	flac = "github.com/mewkiz/flac"
)

type module struct {
	path, version string
	patches       []patch
}

type patch struct {
	name  string
	files []change
}

type change struct {
	path, before, after string
}

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "check" && os.Args[1] != "apply") {
		fmt.Fprintln(os.Stderr, "usage: go run ./scripts/vendor-patches check|apply")
		os.Exit(2)
	}
	if err := run(os.Args[1] == "apply"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func command(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "LC_ALL=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s: %w\n%s", cmd, err, stderr.String())
	}
	if name == "git" {
		// git apply --verbose reports shifted hunks on stderr, even on success.
		for line := range strings.Lines(stderr.String()) {
			if strings.Contains(line, "offset ") || strings.Contains(line, "fuzz ") || strings.HasPrefix(line, "warning:") {
				return "", fmt.Errorf("%s: refresh patch metadata\n%s", cmd, stderr.String())
			}
		}
	}
	return string(out), nil
}

func run(apply bool) error {
	tmp, err := os.MkdirTemp("", "lilt-vendor-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	// -mod=mod may update both files. Give Go disposable copies, including
	// when resolving the package graph for go mod vendor -o.
	for _, name := range []string{"go.mod", "go.sum"} {
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tmp, name), data, 0600); err != nil {
			return err
		}
	}
	out, err := command(tmp, "go", "mod", "edit", "-json")
	if err != nil {
		return err
	}
	var modfile struct {
		Require []struct{ Path, Version string }
	}
	if err := json.Unmarshal([]byte(out), &modfile); err != nil {
		return err
	}
	mods := []module{{path: mygo}, {path: flac}}
	for i := range mods {
		for _, req := range modfile.Require {
			if req.Path == mods[i].path {
				mods[i].version = req.Version
			}
		}
		if mods[i].version == "" {
			return fmt.Errorf("go.mod: missing requirement for %s", mods[i].path)
		}
	}
	if err := loadPatches("patches", mods); err != nil {
		return err
	}
	if apply {
		if err := rebuild(".", tmp, mods); err != nil {
			return err
		}
	}
	return check(tmp, mods)
}

func check(tmp string, mods []module) error {
	if err := checkVersions(".", mods); err != nil {
		return err
	}
	for _, m := range mods {
		dir, err := command(tmp, "go", "list", "-mod=mod", "-m", "-f", "{{.Dir}}", m.path)
		if err == nil {
			_, err = os.Stat(strings.TrimSpace(dir))
		}
		if err != nil {
			return fmt.Errorf("cannot locate %s in module cache: %w\nrun go mod download %s@%s", m.path, err, m.path, m.version)
		}
	}
	if err := rebuild(tmp, tmp, mods); err != nil {
		return err
	}
	var problems []error
	for _, m := range mods {
		for _, p := range m.patches {
			// Allow Windows checkouts here. The tree comparison below still
			// rejects every whitespace change except CRLF vs LF.
			if err := p.git(".", m.path, "--reverse", "--check", "--ignore-space-change"); err != nil {
				problems = append(problems, err)
			}
		}
		dir := filepath.Join("vendor", m.path)
		eol, err := compareTrees(filepath.Join(tmp, dir), dir)
		if err != nil {
			problems = append(problems, err)
		}
		fmt.Printf("%s %s: %d patches, %d files differ only by CRLF/LF\n", m.path, m.version, len(m.patches), len(eol))
	}
	return errors.Join(problems...)
}

func checkVersions(root string, mods []module) error {
	name := filepath.Join(root, "vendor", "modules.txt")
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	for _, m := range mods {
		header := "# " + m.path + " " + m.version
		found := false
		for line := range strings.Lines(string(data)) {
			if strings.HasPrefix(line, "# "+m.path+" ") {
				if found || strings.TrimSpace(line) != header {
					return fmt.Errorf("%s: expected %q from go.mod, got %q", name, header, strings.TrimSpace(line))
				}
				found = true
			}
		}
		if !found {
			return fmt.Errorf("%s: missing %q", name, header)
		}
	}
	return nil
}

var indexLine = regexp.MustCompile(`(?m)^index ([0-9a-f]+)\.\.([0-9a-f]+)`)

func loadPatches(dir string, mods []module) error {
	names, err := tree(dir)
	if err != nil {
		return err
	}
	owners := make(map[string]string)
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if !strings.HasSuffix(name, ".patch") {
			continue
		}
		var m *module
		for i := range mods {
			if !strings.Contains(name, "/") && strings.HasPrefix(name, filepath.Base(mods[i].path)+"-"+mods[i].version+"-") {
				m = &mods[i]
				break
			}
		}
		if m == nil {
			return fmt.Errorf("%s: orphan patch or version does not match go.mod", name)
		}
		abs, err := filepath.Abs(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		p := patch{name: abs}
		data, err := os.ReadFile(abs)
		if err != nil {
			return err
		}
		stats, err := command(".", "git", "apply", "--numstat", "-z", abs)
		if err != nil {
			return err
		}
		indexes := indexLine.FindAllStringSubmatch(string(data), -1)
		rows := strings.Split(strings.TrimSuffix(stats, "\x00"), "\x00")
		if len(indexes) != len(rows) {
			return fmt.Errorf("%s: expected a Git index line for each file", name)
		}
		for i, row := range rows {
			fields := strings.SplitN(row, "\t", 3)
			if len(fields) != 3 || !fs.ValidPath(fields[2]) {
				return fmt.Errorf("%s: invalid git numstat record %q", name, row)
			}
			path := fields[2]
			key := m.path + "/" + path
			if other := owners[key]; other != "" {
				return fmt.Errorf("%s and %s both modify %s", other, name, key)
			}
			owners[key] = name
			p.files = append(p.files, change{path, indexes[i][1], indexes[i][2]})
		}
		m.patches = append(m.patches, p)
	}
	for _, m := range mods {
		if len(m.patches) == 0 {
			return fmt.Errorf("no patches for %s %s", m.path, m.version)
		}
	}
	return nil
}

func (p patch) git(root, mod string, flags ...string) error {
	args := []string{"-c", "core.autocrlf=false", "apply", "--verbose", "--directory=vendor/" + mod}
	_, err := command(root, "git", append(append(args, flags...), p.name)...)
	return err
}

// Delegate package selection, build tags, embeds and license files to Go.
func rebuild(root, tmp string, mods []module) error {
	dest := filepath.Join(root, "vendor")
	if _, err := command(".", "go", "mod", "vendor", "-modfile="+filepath.Join(tmp, "go.mod"), "-o", dest); err != nil {
		return fmt.Errorf("%w\nif the module cache is incomplete, run go mod download", err)
	}
	if err := checkVersions(root, mods); err != nil {
		return err
	}
	for _, name := range []string{"mygo.test", "text.test", "ui.test"} {
		if err := os.Remove(filepath.Join(dest, mygo, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, m := range mods {
		for _, p := range m.patches {
			if err := p.git(root, m.path, "--check"); err != nil {
				return err
			}
			for _, file := range p.files {
				if err := checkBlob(filepath.Join(dest, m.path, file.path), file.before); err != nil {
					return fmt.Errorf("%s: %w", p.name, err)
				}
			}
			if err := p.git(root, m.path); err != nil {
				return err
			}
			for _, file := range p.files {
				if err := checkBlob(filepath.Join(dest, m.path, file.path), file.after); err != nil {
					return fmt.Errorf("%s: %w", p.name, err)
				}
			}
		}
	}
	return nil
}

func checkBlob(path, prefix string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) && strings.Trim(prefix, "0") == "" {
		return nil
	}
	if err != nil {
		return err
	}
	hash := sha1.New() // Git blob IDs in the patch index lines.
	fmt.Fprintf(hash, "blob %d\x00", len(data))
	hash.Write(data)
	got := fmt.Sprintf("%x", hash.Sum(nil))
	if !strings.HasPrefix(got, prefix) {
		return fmt.Errorf("%s: stale patch index %s, got %s", path, prefix, got)
	}
	return nil
}

func tree(root string) (map[string]fs.FileMode, error) {
	paths := make(map[string]fs.FileMode)
	err := fs.WalkDir(os.DirFS(root), ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil {
			paths[path] = d.Type()
		}
		return err
	})
	return paths, err
}

func compareTrees(expected, actual string) (eol []string, err error) {
	want, err := tree(expected)
	if err != nil {
		return nil, err
	}
	got, err := tree(actual)
	if err != nil {
		return nil, err
	}
	var problems []error
	for _, path := range slices.Sorted(maps.Keys(want)) {
		name := filepath.Join(actual, path)
		mode, exists := got[path]
		delete(got, path)
		switch {
		case !exists:
			problems = append(problems, fmt.Errorf("missing: %s", name))
			continue
		case mode != want[path]:
			problems = append(problems, fmt.Errorf("file type differs: %s", name))
			continue
		case mode.IsDir():
			continue
		}
		a, err := os.ReadFile(filepath.Join(expected, path))
		if err != nil {
			return eol, err
		}
		b, err := os.ReadFile(name)
		if err != nil {
			return eol, err
		}
		if bytes.Equal(a, b) {
			continue
		}
		lf := func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }
		if !bytes.ContainsRune(a, 0) && bytes.Equal(lf(a), lf(b)) {
			eol = append(eol, path)
		} else {
			problems = append(problems, fmt.Errorf("content differs: %s", name))
		}
	}
	for _, path := range slices.Sorted(maps.Keys(got)) {
		problems = append(problems, fmt.Errorf("extra: %s", filepath.Join(actual, path)))
	}
	return eol, errors.Join(problems...)
}
