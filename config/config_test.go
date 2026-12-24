package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, name, data string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(data), 0640); err != nil {
		t.Fatal(err)
	}
}

func contents(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSnapshot(t *testing.T) {
	f := File{Name: filepath.Join(t.TempDir(), "site.json")}
	key := []string{"a.b", "key"}
	if ok, err := f.Exists(key); ok || err != nil {
		t.Fatal(ok, err)
	}
	write(t, f.Name, `{"a.b":{"key":null}}`)
	if ok, err := f.Exists(key); ok || err != nil {
		t.Fatal(ok, err)
	}
	fresh := File{Name: f.Name}
	if v, ok, err := fresh.Get(key); v != nil || !ok || err != nil {
		t.Fatal(v, ok, err)
	}
	if err := f.Set([]string{"new"}, true, false); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.Exists(key); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, _ := fresh.Exists([]string{"new"}); ok {
		t.Fatal("snapshot changed")
	}
	write(t, f.Name, `{"number":9007199254740993,"extra":{"x":1,"x":1.2300e+99},"a.b":{"key":42}}`)
	if err := f.Unset(key, false); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := f.Get([]string{"number"}); !ok || err != nil || v != json.Number("9007199254740993") {
		t.Fatal(v, ok, err)
	}
	data := contents(t, f.Name)
	if !strings.Contains(data, `"a.b": {}`) || strings.Count(data, `"x":`) != 2 || !strings.Contains(data, "1.2300e+99") {
		t.Fatal(data)
	}
	if err := f.Set([]string{"extra", "x"}, nil, true); err == nil || contents(t, f.Name) != data {
		t.Fatal(err)
	}
	if err := os.Chmod(f.Name, 0640); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(key, nil, false); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(f.Name); err != nil || info.Mode().Perm() != 0640 {
		t.Fatal(info, err)
	}
}

func TestPlaceholders(t *testing.T) {
	f := File{Name: filepath.Join(t.TempDir(), "site")}
	path := []string{"x"}
	for _, s := range []string{"", " \t\n"} {
		write(t, f.Name, s)
		if err := f.Unset(path, false); err != nil || contents(t, f.Name) != s {
			t.Fatal(err)
		}
		if err := f.Set(path, 1, false); err != nil || contents(t, f.Name) != "{\n  \"x\": 1\n}\n" {
			t.Fatal(err)
		}
		if err := f.Unset(path, false); err != nil || contents(t, f.Name) != "{}\n" {
			t.Fatal(err)
		}
	}
	f.Name += "2"
	if err := f.Unset(path, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.Name); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := f.Set(path, false, false); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(f.Name); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
}

func TestRejectInvalid(t *testing.T) {
	path := []string{"a", "b"}
	for _, doc := range []string{`null`, `[]`, `{}{}`, `{"x":`, `{"a":null}`, `{"a":[]}`, `{"a":1}`, `{"a":{},"\u0061":{}}`, `{"a":{"x":1,"x":2}}`} {
		f := File{Name: filepath.Join(t.TempDir(), "site")}
		write(t, f.Name, doc)
		if _, err := f.Exists(path); err == nil || f.Set(path, 1, true) == nil || f.Unset(path, true) == nil || contents(t, f.Name) != doc {
			t.Error(doc)
		}
	}
}

func TestStructure(t *testing.T) {
	f := File{Name: filepath.Join(t.TempDir(), "site")}
	path := []string{"p", "k"}
	// Columns are null, scalar, object, flat array, nested array, delete.
	for old, allowed := range map[string]string{"null": "yyyyyy", "1": "yyyyyy", "{}": "nnynnn", "[]": "nnnyyy", "[{}]": "nnnnyn", "[[]]": "nnnnyn"} {
		for i, next := range []string{"null", "1", "{}", "[null]", "[{}]", ""} {
			for _, force := range []bool{false, true} {
				doc := `{"p":{"k":` + old + `}}`
				write(t, f.Name, doc)
				var err error
				if next == "" {
					err = f.Unset(path, force)
				} else {
					err = f.Set(path, json.RawMessage(next), force)
				}
				if force || allowed[i] == 'y' {
					if err != nil {
						t.Fatal(old, next, force, err)
					}
					if next == "" {
						if ok, _ := f.Exists(path); ok {
							t.Fatal("not deleted")
						}
					}
				} else {
					var conflict *StructureError
					if !errors.As(err, &conflict) || strings.Join(conflict.Path, ".") != "p.k" || contents(t, f.Name) != doc {
						t.Fatal(old, next, err)
					}
				}
			}
		}
	}
}

func TestSymlinkDestination(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "site")
	f := File{Name: filepath.Join(dir, "link")}
	if err := os.Symlink("site", f.Name); err != nil {
		t.Skip(err)
	}
	for _, value := range []bool{true, false} {
		if err := f.Set([]string{"a"}, value, false); err != nil {
			t.Fatal(err)
		}
		target := File{Name: name}
		if v, ok, err := target.Get([]string{"a"}); v != value || !ok || err != nil {
			t.Fatal(v, ok, err)
		}
		if link, err := os.Readlink(f.Name); err != nil || link != "site" {
			t.Fatal(link, err)
		}
	}
	if err := f.Unset([]string{"a"}, false); err != nil || contents(t, name) != "{}\n" {
		t.Fatal(err)
	}
}

func TestRenameFailure(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "data.json")
	write(t, name, "{}")
	failed := errors.New("rename failed")
	err := writeAtomic(name, []byte("new"), 0600, func(temp, target string) error {
		if filepath.Dir(temp) != dir || target != name || contents(t, temp) != "new" {
			t.Fatal(temp, target)
		}
		return failed
	})
	if !errors.Is(err, failed) || contents(t, name) != "{}" {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

func TestDecodedValuesAreIndependent(t *testing.T) {
	f := File{Name: filepath.Join(t.TempDir(), "settings")}
	write(t, f.Name, `{"data":{"n":[null,12345678901234567890]},"dup":[{"x":1,"x":2}]}`)
	path := []string{"data"}
	v, ok, err := f.Get(path)
	if err != nil || !ok {
		t.Fatal(v, ok, err)
	}
	v.(map[string]any)["n"].([]any)[1] = true
	v, ok, err = f.Get(path)
	if err != nil || !ok || v.(map[string]any)["n"].([]any)[1] != json.Number("12345678901234567890") {
		t.Fatal(v, err)
	}
	if _, err := f.Exists([]string{"dup"}); err == nil {
		t.Fatal("duplicate key in requested object")
	}
	for _, path := range [][]string{nil, {}, {"x", ""}} {
		if _, err := f.Exists(path); err == nil || f.Set(path, true, true) == nil || f.Unset(path, true) == nil {
			t.Error(path)
		}
	}
}

func TestConcurrentReadersSeeCompleteDocuments(t *testing.T) {
	f := File{Name: filepath.Join(t.TempDir(), "site.json")}
	path := []string{"value"}
	if err := f.Set(path, 0, false); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		for {
			data, err := os.ReadFile(f.Name)
			if err != nil {
				result <- err
				return
			}
			if !json.Valid(data) {
				result <- errors.New("partial JSON document")
				return
			}
			select {
			case <-done:
				result <- nil
				return
			default:
			}
		}
	}()
	for i := 1; i <= 10; i++ {
		if err := f.Set(path, i, false); err != nil {
			t.Error(err)
			break
		}
	}
	close(done)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestUnicodeKeys(t *testing.T) {
	f := File{Name: filepath.Join(t.TempDir(), "site")}
	for _, doc := range []string{`{"\ud800":"initial"}`, `{"k":1,"\udc00":2}`} {
		write(t, f.Name, doc)
		if err := f.Set([]string{"other"}, true, true); err == nil || contents(t, f.Name) != doc {
			t.Fatal(doc, err)
		}
	}
	write(t, f.Name, `{"\ud83c\udf10":1,"\\ud800":2,"\ufffd":3}`)
	if err := f.Set([]string{"other"}, true, false); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"🌐", `\ud800`, "�"} {
		if ok, err := f.Exists([]string{key}); !ok || err != nil {
			t.Fatal(key, err)
		}
	}
}

func TestSetCreatesPrivateDirectories(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0750); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(root, "one", "two")
	f := File{Name: filepath.Join(parent, "settings.json")}
	path := []string{"theme"}
	if ok, err := f.Exists(path); ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := f.Unset(path, false); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(path, make(chan int), false); err == nil {
		t.Fatal("invalid value accepted")
	}
	if _, err := os.Stat(filepath.Dir(parent)); !os.IsNotExist(err) {
		t.Fatalf("unexpected parent before successful Set: %v", err)
	}
	if err := f.Set(path, "dark", false); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]os.FileMode{root: 0750, filepath.Dir(parent): 0700, parent: 0700, f.Name: 0600} {
		if info, err := os.Stat(name); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: got %v, %v, want %o", name, info, err, want)
		}
	}
}

func TestSetCreatesMissingLinkTargetParents(t *testing.T) {
	dir := t.TempDir()
	f := File{Name: filepath.Join(dir, "link")}
	if err := os.Symlink("nested/config.json", f.Name); err != nil {
		t.Skip(err)
	}
	if err := f.Set([]string{"theme"}, "dark", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Readlink(f.Name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "nested", "config.json")); err != nil {
		t.Fatal(err)
	}
}
