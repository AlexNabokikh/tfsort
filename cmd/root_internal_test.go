package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AlexNabokikh/tfsort/internal/hclsort"
)

const (
	unsortedA = "variable \"b\" {}\nvariable \"a\" {}\n"
	sortedA   = "variable \"a\" {}\n\nvariable \"b\" {}\n"
	unsortedB = "output \"d\" {}\noutput \"c\" {}\n"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func assertContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s: got %q, want %q", filepath.Base(path), got, want)
	}
}

func TestProcessPathsOutput(t *testing.T) {
	setup := func(t *testing.T) (string, string, string, string) {
		t.Helper()
		dir := t.TempDir()
		a, b := filepath.Join(dir, "a.tf"), filepath.Join(dir, "b.tf")
		writeFile(t, a, unsortedA)
		writeFile(t, b, unsortedB)
		return dir, a, b, filepath.Join(t.TempDir(), "out.tf")
	}

	t.Run("single file", func(t *testing.T) {
		_, a, _, out := setup(t)
		if err := processPaths(hclsort.NewIngestor(), []string{a}, false, out); err != nil {
			t.Fatal(err)
		}
		assertContent(t, a, unsortedA)
		assertContent(t, out, sortedA)
	})

	t.Run("directory is refused and left alone", func(t *testing.T) {
		dir, a, b, out := setup(t)
		if err := processPaths(hclsort.NewIngestor(), []string{dir}, false, out); err == nil {
			t.Error("expected an error for a directory with --out")
		}
		assertContent(t, a, unsortedA)
		assertContent(t, b, unsortedB)
	})

	t.Run("several files are refused", func(t *testing.T) {
		_, a, b, out := setup(t)
		writeFile(t, out, "# old\n")
		if err := processPaths(hclsort.NewIngestor(), []string{a, b}, false, out); err == nil {
			t.Error("expected an error for several files with --out")
		}
		assertContent(t, out, "# old\n")
	})
}
