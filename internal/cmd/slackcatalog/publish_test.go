package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const priorGenerationMode = 0o400

func writePriorGeneration(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, priorGenerationMode); err != nil {
		t.Fatal(err)
	}
}

func TestSecondOutputFailurePreservesPriorGeneration(t *testing.T) {
	for _, firstExists := range []bool{false, true} {
		t.Run(map[bool]string{true: "replace", false: "create"}[firstExists], func(t *testing.T) {
			directory := t.TempDir()
			methods := filepath.Join(directory, "methods.json")
			coverage := filepath.Join(directory, "sdk.json")
			if firstExists {
				writePriorGeneration(t, methods, "prior methods")
			}
			if err := os.WriteFile(coverage, []byte("prior coverage"), 0o600); err != nil {
				t.Fatal(err)
			}
			unrelated := filepath.Join(directory, "unrelated")
			if err := os.WriteFile(unrelated, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
			renamed := false
			err := publishJSON([]jsonOutput{{methods, map[string]bool{"new": true}}, {coverage, map[string]bool{"new": true}}}, func(source, target string) error {
				if target == coverage {
					return errors.New("fixture second publication failed")
				}
				renamed = true
				return os.Rename(source, target)
			})
			if err == nil || !renamed {
				t.Fatalf("expected second output failure after first published: %v", err)
			}
			body, err := os.ReadFile(methods)
			if firstExists {
				if err != nil || string(body) != "prior methods" {
					t.Fatalf("prior methods lost: %s %v", body, err)
				}
				info, _ := os.Stat(methods)
				if info.Mode().Perm() != priorGenerationMode {
					t.Fatal("prior file permissions changed")
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("failed generation left first output: %s %v", body, err)
			}
			body, err = os.ReadFile(coverage)
			if err != nil || string(body) != "prior coverage" {
				t.Fatalf("prior coverage lost: %s %v", body, err)
			}
			body, err = os.ReadFile(unrelated)
			if err != nil || string(body) != "keep" {
				t.Fatal("unrelated file changed")
			}
			files, err := os.ReadDir(directory)
			if err != nil {
				t.Fatal(err)
			}
			for _, file := range files {
				if strings.HasPrefix(file.Name(), ".slackcatalog-") {
					t.Fatal("temporary publication file leaked")
				}
			}
		})
	}
}

func TestPairPublicationPreflightsAllOutputs(t *testing.T) {
	for _, failure := range []string{"encoding", "directory", "same-path", "alias", "symlink"} {
		t.Run(failure, func(t *testing.T) {
			directory := t.TempDir()
			first := filepath.Join(directory, "methods.json")
			second := filepath.Join(directory, "sdk.json")
			if err := os.WriteFile(first, []byte("prior"), 0o600); err != nil {
				t.Fatal(err)
			}
			outputs := []jsonOutput{{first, map[string]bool{"new": true}}, {second, map[string]bool{"new": true}}}
			switch failure {
			case "encoding":
				outputs[1].value = make(chan int)
			case "directory":
				if err := os.Mkdir(second, 0o700); err != nil {
					t.Fatal(err)
				}
			case "same-path":
				outputs[1].path = first
			case "alias":
				alias := filepath.Join(directory, "alias")
				if err := os.Symlink(directory, alias); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
				outputs[1].path = filepath.Join(alias, filepath.Base(first))
			case "symlink":
				if err := os.Symlink(first, second); err != nil {
					t.Fatal(err)
				}
			}
			if err := publishJSON(outputs, os.Rename); err == nil {
				t.Fatal("invalid pair accepted")
			}
			body, err := os.ReadFile(first)
			if err != nil || string(body) != "prior" {
				t.Fatalf("first output changed before second validated: %s %v", body, err)
			}
		})
	}
}

func TestPairPublicationUpdatesBothOutputs(t *testing.T) {
	directory := t.TempDir()
	first, second := filepath.Join(directory, "methods.json"), filepath.Join(directory, "sdk.json")
	if err := publishJSON([]jsonOutput{{first, map[string]bool{"methods": true}}, {second, map[string]bool{"sdk": true}}}, os.Rename); err != nil {
		t.Fatal(err)
	}
	for path, expected := range map[string]string{first: `"methods": true`, second: `"sdk": true`} {
		body, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(body), expected) {
			t.Fatalf("published output missing: %s %v", body, err)
		}
	}
}

func TestBackupRejectsReplacedOutput(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "methods.json")
	writePriorGeneration(t, path, "first")
	prior, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, filepath.Join(dir, "original")); err != nil {
		t.Fatal(err)
	}
	writePriorGeneration(t, path, "other")
	if backup, err := backupFile(path, prior); err == nil || backup != "" {
		t.Fatal("catalog backed up a different file than the one checked")
	}
}

func TestCatalogBackupSizeLimit(t *testing.T) {
	t.Parallel()
	const limit = 8 << 20
	for _, tc := range []struct {
		name string
		size int64
	}{
		{"at limit", limit},
		{"over limit", limit + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			first, second := filepath.Join(dir, "methods.json"), filepath.Join(dir, "sdk.json")
			writePriorGeneration(t, first, "prior")
			if err := os.WriteFile(second, []byte("original"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(second, tc.size); err != nil {
				t.Fatal(err)
			}
			calls := 0
			err := publishJSON([]jsonOutput{{first, "one"}, {second, "two"}}, func(from, to string) error {
				calls++
				return os.Rename(from, to)
			})
			if tc.size == limit {
				if err != nil || calls != 2 {
					t.Fatalf("valid backup rejected: calls=%d err=%v", calls, err)
				}
			} else {
				if err == nil || calls != 0 {
					t.Fatal("oversized backup allowed publication")
				}
				if info, err := os.Stat(second); err != nil || info.Size() != tc.size {
					t.Fatal("prior catalog was truncated")
				}
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
				t.Fatal("catalog staging files leaked")
			}
		})
	}
}

func TestCatalogOutputFitsNextBackup(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "methods.json")
	const limit = 8 << 20
	// JSON string quotes and the final newline occupy three bytes.
	value := strings.Repeat("x", limit-3)
	if err := writeJSON(path, value); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(path, value+"x"); err == nil {
		t.Fatal("published a catalog too large to back up on the next run")
	}
	if info, err := os.Stat(path); err != nil || info.Size() != limit {
		t.Fatal("previous generation was replaced")
	}
}

func TestCatalogResolvesParentBeforeDotDot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	physical := filepath.Join(dir, "physical", "nested")
	if err := os.MkdirAll(physical, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(physical, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	unrelated := filepath.Join(dir, "methods.json")
	writePriorGeneration(t, unrelated, "keep")
	path := alias + "/../methods.json"
	if err := writeJSON(path, "new"); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(unrelated); err != nil || string(body) != "keep" {
		t.Fatal("replaced unrelated catalog")
	}
	if body, err := os.ReadFile(path); err != nil || string(body) != "\"new\"\n" {
		t.Fatal("catalog missing at selected destination")
	}
}
