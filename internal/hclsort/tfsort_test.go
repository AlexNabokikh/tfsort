package hclsort_test

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexNabokikh/tfsort/internal/hclsort"
	"github.com/google/go-cmp/cmp"
)

const (
	testDataBaseDir  = "testdata"
	validFilePath    = "testdata/valid.tf"
	validTofuPath    = "testdata/valid.tofu"
	expectedTfPath   = "testdata/expected.tf"
	expectedTofuPath = "testdata/expected.tofu"
	outputFile       = "output.tf"
)

func setupTestDir(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(testDataBaseDir); os.IsNotExist(err) {
		err = os.Mkdir(testDataBaseDir, 0755)
		if err != nil {
			t.Fatalf("Failed to create testdata directory: %v", err)
		}
	}
}

func cleanupTestFiles(t *testing.T, files ...string) {
	t.Helper()
	for _, file := range files {
		_ = os.Chmod(file, 0600)
		_ = os.Remove(file)
	}
}

func mockStdin(t *testing.T, content string) func() {
	t.Helper()
	originalStdin := os.Stdin
	r, w, errPipe := os.Pipe()
	if errPipe != nil {
		t.Fatalf("Failed to create pipe for stdin mock: %v", errPipe)
	}

	go func() {
		defer w.Close()
		_, errWrite := w.WriteString(content)
		if errWrite != nil {
			t.Logf("Error writing to stdin mock: %v", errWrite)
		}
	}()

	os.Stdin = r //nolint:reassign //common pattern for mocking standard I/O in tests

	return func() {
		os.Stdin = originalStdin //nolint:reassign //common pattern for mocking standard I/O in tests
		if errClose := r.Close(); errClose != nil {
			t.Logf("Error closing mocked stdin reader: %v", errClose)
		}
	}
}

func captureOutput(t *testing.T, action func()) string {
	t.Helper()
	oldStdout := os.Stdout
	r, w, errPipe := os.Pipe()
	if errPipe != nil {
		t.Fatalf("Failed to create pipe for stdout capture: %v", errPipe)
	}
	os.Stdout = w //nolint:reassign //common pattern for mocking standard I/O in tests

	action()

	if errClose := w.Close(); errClose != nil {
		t.Logf("Warning: failed to close writer for stdout capture: %v", errClose)
	}
	os.Stdout = oldStdout //nolint:reassign //common pattern for mocking standard I/O in tests

	outBytes, errRead := io.ReadAll(r)
	if errRead != nil {
		t.Fatalf("Failed to read from stdout capture pipe: %v", errRead)
	}
	if errClose := r.Close(); errClose != nil {
		t.Logf("Warning: failed to close reader for stdout capture: %v", errClose)
	}
	return string(outBytes)
}

func TestCheckFileExtension(t *testing.T) {
	setupTestDir(t)

	ingestor := hclsort.NewIngestor()
	allowedTypes := ingestor.AllowedTypes

	invalidExtFile := filepath.Join(testDataBaseDir, "invalid_file.txt")
	if err := os.WriteFile(invalidExtFile, []byte("data"), 0600); err != nil {
		t.Fatalf("Failed to create invalid extension file: %v", err)
	}
	defer cleanupTestFiles(t, invalidExtFile)

	t.Run("Valid Terraform File Path", func(t *testing.T) {
		if err := hclsort.CheckFileExtension(validFilePath, allowedTypes); err != nil {
			t.Errorf("Unexpected error for valid .tf file path: %v", err)
		}
	})

	t.Run("Valid OpenTofu File Path", func(t *testing.T) {
		if err := hclsort.CheckFileExtension(validTofuPath, allowedTypes); err != nil {
			t.Errorf("Unexpected error for valid .tofu file path: %v", err)
		}
	})

	t.Run("Path with valid extension (file existence not checked)", func(t *testing.T) {
		err := hclsort.CheckFileExtension("nonExistentFile.tf", allowedTypes)
		if err != nil {
			t.Errorf(
				"Expected no error for a path with a valid extension (.tf), but got: %v",
				err,
			)
		}
	})

	t.Run("Path with unsupported extension", func(t *testing.T) {
		err := hclsort.CheckFileExtension(invalidExtFile, allowedTypes)
		if err == nil {
			t.Error(
				"Expected error for unsupported file type (.txt) but got nil",
			)
		} else if !strings.Contains(
			err.Error(),
			"not a supported Terraform/HCL type",
		) {
			t.Errorf(
				"Expected 'not a supported Terraform/HCL type' error, but got: %v",
				err,
			)
		}
	})

	t.Run("Path with empty extension", func(t *testing.T) {
		if err := hclsort.CheckFileExtension("fileWithNoExtension", allowedTypes); err != nil {
			t.Errorf(
				"Expected no error for a path with no extension, but got: %v",
				err,
			)
		}
	})

	t.Run("Path with only a dot (treated as no extension)", func(t *testing.T) {
		if err := hclsort.CheckFileExtension(".", allowedTypes); err != nil {
			t.Errorf(
				"Expected no error for a path that is just a dot ('.'), but got: %v",
				err,
			)
		}
	})
}

func TestWriteSortedContent(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty"},
		{name: "whitespace only", input: "\n \t\r\n"},
		{name: "comment only", input: "\n# keep this comment\n\n", want: "# keep this comment\n"},
		{name: "nonempty", input: "locals {\n  value = true\n}\n\n", want: "locals {\n  value = true\n}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "output.tf")
			if err := os.WriteFile(path, []byte("previous output\n"), 0600); err != nil {
				t.Fatalf("seed output file: %v", err)
			}

			content := []byte(tc.input)
			for pass := range 2 {
				if err := hclsort.WriteSortedContent(path, "", false, content, false); err != nil {
					t.Fatalf("write pass %d: %v", pass+1, err)
				}
				got, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("read pass %d: %v", pass+1, err)
				}
				if string(got) != tc.want {
					t.Errorf("pass %d: output = %q, want %q", pass+1, got, tc.want)
				}
				content = got
			}
		})
	}
}

//gocyclo:ignore
func TestParse(t *testing.T) {
	setupTestDir(t)

	validTestContentBytes, errReadFile := os.ReadFile(validFilePath)
	if errReadFile != nil {
		t.Fatalf("Failed to read %s: %v. Ensure it exists and contains unsorted HCL.", validFilePath, errReadFile)
	}
	validTestContentForStdin := string(validTestContentBytes)

	expectedSortedTestContentBytes, errReadFile := os.ReadFile(expectedTfPath)
	if errReadFile != nil {
		t.Fatalf("Failed to read %s: %v. Ensure it exists and contains sorted HCL.", expectedTfPath, errReadFile)
	}
	expectedSortedTestContent := string(expectedSortedTestContentBytes)
	normalizedExpectedSortedContent := strings.TrimSpace(expectedSortedTestContent) + "\n"

	expectedSortedTofuContentBytes, errReadFile := os.ReadFile(expectedTofuPath)
	if errReadFile != nil {
		t.Fatalf("Failed to read %s: %v. Ensure it exists and contains sorted HCL.", expectedTofuPath, errReadFile)
	}
	normalizedExpectedSortedTofuContent := strings.TrimSpace(string(expectedSortedTofuContentBytes)) + "\n"

	ingestor := hclsort.NewIngestor()
	invalidHclFile := filepath.Join(testDataBaseDir, "invalid_syntax.tf")
	unwritableOutputFile := filepath.Join(testDataBaseDir, "unwritable_output.tf")
	unreadableInputFile := filepath.Join(testDataBaseDir, "unreadable_input.tf")

	defer cleanupTestFiles(
		t,
		outputFile,
		invalidHclFile,
		unwritableOutputFile,
		unreadableInputFile,
	)

	t.Run("File does not exist", func(t *testing.T) {
		err := ingestor.Parse("nonExistentFile.tf", outputFile, false, false)
		if err == nil {
			t.Error("Expected error for non-existent file but got nil")
		} else if !strings.Contains(err.Error(), "no such file or directory") &&
			!strings.Contains(err.Error(), "error reading file") {
			t.Errorf(
				"Expected 'no such file' or 'error reading file' error, but got: %v",
				err,
			)
		}
	})

	t.Run("Input file read error", func(t *testing.T) {
		if err := os.WriteFile(unreadableInputFile, []byte(`variable "a" {}`), 0600); err != nil {
			t.Fatalf("Failed to create file for read error test: %v", err)
		}

		errChmod := os.Chmod(unreadableInputFile, 0000)
		if errChmod != nil {
			t.Logf("Warning: Could not set input file permissions to 0000: %v", errChmod)
			_, readErrAttempt := os.ReadFile(unreadableInputFile)
			if readErrAttempt == nil {
				_ = os.Chmod(unreadableInputFile, 0600)
				t.Skipf("Skipping read error test: unable to make file %s unreadable by owner", unreadableInputFile)
			}
		}
		defer func() { _ = os.Chmod(unreadableInputFile, 0600) }()

		errParse := ingestor.Parse(unreadableInputFile, outputFile, false, false)
		switch {
		case errParse == nil:
			t.Errorf("Expected error when reading input file with permissions 0000 but got nil")
		case !strings.Contains(errParse.Error(), "error reading file"):
			t.Errorf("Expected 'error reading file' error, but got: %v", errParse)
		}
	})

	t.Run("Invalid HCL Syntax from file", func(t *testing.T) {
		invalidContent := []byte(`variable "a" { type = string`)
		if err := os.WriteFile(invalidHclFile, invalidContent, 0600); err != nil {
			t.Fatalf("Failed to create invalid HCL file: %v", err)
		}

		errParse := ingestor.Parse(invalidHclFile, outputFile, false, false)
		if errParse == nil {
			t.Error("Expected error for invalid HCL syntax but got nil")
		} else if !strings.Contains(errParse.Error(), "error parsing HCL content") {
			t.Errorf("Expected HCL parsing error, but got: %v", errParse)
		}
	})

	t.Run("Write to output file (.tf)", func(t *testing.T) {
		cleanupTestFiles(t, outputFile)

		if err := ingestor.Parse(validFilePath, outputFile, false, false); err != nil {
			t.Fatalf("Parse failed unexpectedly: %v", err)
		}

		if _, errStat := os.Stat(outputFile); os.IsNotExist(errStat) {
			t.Fatal("Output file was not created")
		}

		outFileBytes, errRead := os.ReadFile(outputFile)
		if errRead != nil {
			t.Fatalf("Failed to read output file %s: %v", outputFile, errRead)
		}

		if string(outFileBytes) != normalizedExpectedSortedContent {
			t.Errorf("Output file content mismatch.\nExpected:\n%s\nGot:\n%s",
				normalizedExpectedSortedContent, string(outFileBytes))
		}
	})

	t.Run("Write to output file (.tofu)", func(t *testing.T) {
		cleanupTestFiles(t, outputFile)

		if err := ingestor.Parse(validTofuPath, outputFile, false, false); err != nil {
			t.Fatalf("Parse failed unexpectedly for .tofu file: %v", err)
		}

		if _, errStat := os.Stat(outputFile); os.IsNotExist(errStat) {
			t.Fatal("Output file was not created for .tofu input")
		}

		outFileBytes, errRead := os.ReadFile(outputFile)
		if errRead != nil {
			t.Fatalf("Failed to read output file %s: %v", outputFile, errRead)
		}

		if string(outFileBytes) != normalizedExpectedSortedTofuContent {
			t.Errorf("Output file content mismatch for .tofu.\nExpected:\n%s\nGot:\n%s",
				normalizedExpectedSortedTofuContent, string(outFileBytes))
		}
	})

	t.Run("Write to stdout (dry run from file)", func(t *testing.T) {
		cleanupTestFiles(t, outputFile)

		var parseErr error
		capturedStdout := captureOutput(t, func() {
			parseErr = ingestor.Parse(validFilePath, "", true, false)
		})

		if parseErr != nil {
			t.Fatalf("Parse failed unexpectedly during dry run from file: %v", parseErr)
		}

		if capturedStdout != normalizedExpectedSortedContent {
			t.Errorf("Dry run output mismatch for file input.\nExpected:\n%s\nGot:\n%s",
				normalizedExpectedSortedContent, capturedStdout)
		}

		if _, errStat := os.Stat(outputFile); !os.IsNotExist(errStat) {
			t.Error("Output file was created during dry run from file, but should not have been")
		}
	})

	t.Run("Dry run with output path prints preview without writing", func(t *testing.T) {
		tempDir := t.TempDir()
		inputPath := filepath.Join(tempDir, "input.tf")
		outputPath := filepath.Join(tempDir, "preview.tf")
		input := "variable \"z\" {}\nvariable \"a\" {}\n"
		if err := os.WriteFile(inputPath, []byte(input), 0600); err != nil {
			t.Fatalf("Failed to create synthetic HCL input: %v", err)
		}

		parsed, err := hclsort.ParseHCLContent([]byte(input), inputPath)
		if err != nil {
			t.Fatalf("Failed to parse synthetic HCL input: %v", err)
		}
		expected := strings.TrimSpace(string(hclsort.FormatHCLBytes(
			hclsort.ProcessAndSortBlocks(parsed, ingestor.AllowedBlocks, ingestor.Options),
		))) + "\n"

		var parseErr error
		capturedStdout := captureOutput(t, func() {
			parseErr = ingestor.Parse(inputPath, outputPath, true, false)
		})
		if parseErr != nil {
			t.Fatalf("Parse failed unexpectedly during dry run with output path: %v", parseErr)
		}
		if capturedStdout != expected {
			t.Errorf("Dry run output mismatch.\nExpected:\n%s\nGot:\n%s", expected, capturedStdout)
		}
		if _, errStat := os.Stat(outputPath); !os.IsNotExist(errStat) {
			t.Error("Output file was created during dry run with output path")
		}
		if got, readErr := os.ReadFile(inputPath); readErr != nil || string(got) != input {
			t.Errorf("Input file changed during dry run: got %q, err %v", got, readErr)
		}
	})

	t.Run("Overwrite input file", func(t *testing.T) {
		tempInputFile := filepath.Join(testDataBaseDir, "temp_overwrite.tf")
		if err := os.WriteFile(tempInputFile, validTestContentBytes, 0600); err != nil {
			t.Fatalf("Failed to create temp input file: %v", err)
		}
		defer cleanupTestFiles(t, tempInputFile)

		if err := ingestor.Parse(tempInputFile, "", false, false); err != nil {
			t.Fatalf("Parse failed unexpectedly during overwrite: %v", err)
		}

		modifiedBytes, errRead := os.ReadFile(tempInputFile)
		if errRead != nil {
			t.Fatalf("Failed to read modified input file %s: %v", tempInputFile, errRead)
		}

		if string(modifiedBytes) != normalizedExpectedSortedContent {
			t.Errorf("Overwritten input file content mismatch.\nExpected:\n%s\nGot:\n%s",
				normalizedExpectedSortedContent, string(modifiedBytes))
		}
	})

	t.Run("Error writing to output file (permissions)", func(t *testing.T) {
		if f, errCreate := os.Create(unwritableOutputFile); errCreate == nil {
			_ = f.Close()
			if errChmod := os.Chmod(unwritableOutputFile, 0444); errChmod != nil {
				t.Logf("Warning: Could not set output file to read-only, test might not be effective: %v", errChmod)
			}
		} else {
			t.Fatalf("Failed to create dummy output file for permissions test: %v", errCreate)
		}
		defer func() { _ = os.Chmod(unwritableOutputFile, 0600) }()

		errParse := ingestor.Parse(validFilePath, unwritableOutputFile, false, false)
		switch {
		case errParse == nil:
			t.Error("Expected error when writing to read-only output file but got nil")
		case !strings.Contains(errParse.Error(), "error writing output"):
			t.Errorf("Expected 'error writing output' error, but got: %v", errParse)
		}
	})

	t.Run("Read from stdin, write to stdout", func(t *testing.T) {
		cleanupTestFiles(t, outputFile)

		restoreStdin := mockStdin(t, validTestContentForStdin)
		defer restoreStdin()

		var parseErr error
		capturedStdout := captureOutput(t, func() {
			parseErr = ingestor.Parse(hclsort.StdInPathIdentifier, "", false, true)
		})

		if parseErr != nil {
			t.Fatalf("Parse from stdin to stdout failed unexpectedly: %v", parseErr)
		}

		if capturedStdout != normalizedExpectedSortedContent {
			t.Errorf("Output to stdout from stdin mismatch.\nExpected:\n%s\nGot:\n%s",
				normalizedExpectedSortedContent, capturedStdout)
		}

		if _, errStat := os.Stat(outputFile); !os.IsNotExist(errStat) {
			t.Error("Output file was created during stdin to stdout test, but should not have been")
		}
	})

	t.Run("Read from stdin, write to output file", func(t *testing.T) {
		cleanupTestFiles(t, outputFile)

		restoreStdin := mockStdin(t, validTestContentForStdin)
		defer restoreStdin()

		err := ingestor.Parse(hclsort.StdInPathIdentifier, outputFile, false, true)
		if err != nil {
			t.Fatalf("Parse from stdin to output file failed unexpectedly: %v", err)
		}

		if _, errStat := os.Stat(outputFile); os.IsNotExist(errStat) {
			t.Fatal("Output file was not created when parsing from stdin with -o")
		}

		outFileBytes, errRead := os.ReadFile(outputFile)
		if errRead != nil {
			t.Fatalf("Failed to read output file %s: %v", outputFile, errRead)
		}

		if string(outFileBytes) != normalizedExpectedSortedContent {
			t.Errorf("Output file content mismatch from stdin.\nExpected:\n%s\nGot:\n%s",
				normalizedExpectedSortedContent, string(outFileBytes))
		}
	})

	t.Run("Read from stdin, dry run to stdout", func(t *testing.T) {
		cleanupTestFiles(t, outputFile)

		restoreStdin := mockStdin(t, validTestContentForStdin)
		defer restoreStdin()

		var parseErr error
		capturedStdout := captureOutput(t, func() {
			parseErr = ingestor.Parse(hclsort.StdInPathIdentifier, "", true, true)
		})

		if parseErr != nil {
			t.Fatalf("Parse from stdin with dry-run failed unexpectedly: %v", parseErr)
		}

		if capturedStdout != normalizedExpectedSortedContent {
			t.Errorf("Dry run output to stdout from stdin mismatch.\nExpected:\n%s\nGot:\n%s",
				normalizedExpectedSortedContent, capturedStdout)
		}
		if _, errStat := os.Stat(outputFile); !os.IsNotExist(errStat) {
			t.Error("Output file was created during stdin dry run, but should not have been")
		}
	})

	t.Run("Invalid HCL from stdin", func(t *testing.T) {
		invalidContent := `variable "a" { type = string`
		restoreStdin := mockStdin(t, invalidContent)
		defer restoreStdin()

		err := ingestor.Parse(hclsort.StdInPathIdentifier, outputFile, false, true)
		if err == nil {
			t.Error("Expected error for invalid HCL from stdin but got nil")
		} else {
			if !strings.Contains(err.Error(), "error parsing HCL content") {
				t.Errorf("Expected HCL parsing error from stdin, but got: %v", err)
			}
			if !strings.Contains(err.Error(), hclsort.StdInPathIdentifier) {
				t.Errorf(
					"Expected error message for stdin to contain '%s', but got: %v",
					hclsort.StdInPathIdentifier,
					err.Error(),
				)
			}
		}
	})
}

func TestValidateFilePath(t *testing.T) {
	setupTestDir(t)

	if _, statErr := os.Stat(validFilePath); os.IsNotExist(statErr) {
		if writeErr := os.WriteFile(validFilePath, []byte(`variable "a" {}`), 0600); writeErr != nil {
			t.Fatalf("Failed to create %s for TestValidateFilePath: %v", validFilePath, writeErr)
		}
	}

	t.Run("File path is empty", func(t *testing.T) {
		if err := hclsort.ValidateFilePath(""); err == nil {
			t.Error("Expected error for empty file path but got nil")
		} else if err.Error() != "file path is required" {
			t.Errorf("Expected 'file path is required' error, but got: %v", err)
		}
	})

	t.Run("File not exists", func(t *testing.T) {
		if err := hclsort.ValidateFilePath("nonExistentFile.tf"); err == nil {
			t.Error("Expected error for non-existent file but got nil")
		} else if err.Error() != "file does not exist" {
			t.Errorf("Expected 'file does not exist' error, but got: %v", err)
		}
	})

	t.Run("Path is directory", func(t *testing.T) {
		if err := hclsort.ValidateFilePath(testDataBaseDir); err == nil {
			t.Errorf("Expected error when path is a directory but got nil")
		} else if err.Error() != "path is a directory, not a file" {
			t.Errorf(
				"Expected 'path is a directory, not a file' error, but got: %v",
				err,
			)
		}
	})

	t.Run("Valid File Path", func(t *testing.T) {
		if err := hclsort.ValidateFilePath(validFilePath); err != nil {
			t.Errorf("Unexpected error for valid file path: %v", err)
		}
	})
}

func TestSortRequiredProvidersInBlock(t *testing.T) {
	const hclInput = `
terraform {
  required_providers {
    z = { source = "provider/z" }
    a = { source = "provider/a" }
  }
  required_versions = ">= 1.0"
}
`

	file, err := hclsort.ParseHCLContent([]byte(hclInput), "testfile.tf")
	if err != nil {
		t.Fatalf("ParseHCLContent failed: %v", err)
	}

	sortedFile := hclsort.ProcessAndSortBlocks(file, map[string]bool{}, hclsort.SortOptions{LocalsDepth: 1})

	output := string(hclsort.FormatHCLBytes(sortedFile))

	idxA := strings.Index(output, "a =")
	idxZ := strings.Index(output, "z =")

	if idxA < 0 || idxZ < 0 {
		t.Fatalf("did not find both providers in output:\n%s", output)
	}
	if idxA > idxZ {
		t.Errorf("expected provider “a” to appear before “z”,\noutput was:\n%s", output)
	}
}

func TestSortLocalsBlock(t *testing.T) {
	const hclInput = `
locals {
  other = 42

  blocks = {
    a = {
      list   = [1, 23, 6]
      string = "yes"
    }
    b = {}
    c = {}
  }
}
`

	file, err := hclsort.ParseHCLContent([]byte(hclInput), "test.tf")
	if err != nil {
		t.Fatalf("ParseHCLContent failed: %v", err)
	}

	sortedFile := hclsort.ProcessAndSortBlocks(file, map[string]bool{}, hclsort.SortOptions{LocalsDepth: 1})

	output := string(hclsort.FormatHCLBytes(sortedFile))

	idxBlocks := strings.Index(output, "blocks")
	idxOther := strings.Index(output, "other =")
	if idxBlocks < 0 || idxOther < 0 {
		t.Fatalf("did not find both locals entries in output:\n%s", output)
	}
	if idxBlocks > idxOther {
		t.Errorf("expected blocks before “other”, but got:\n%s", output)
	}

	idxA := strings.Index(output, "a =")
	idxB := strings.Index(output, "b =")
	idxC := strings.Index(output, "c =")
	if idxA >= idxB || idxB >= idxC {
		t.Errorf("expected a < b < c inside blocks, but got:\n%s", output)
	}

	idxList := strings.Index(output, "list")
	idxString := strings.Index(output, "string")
	if idxList < 0 || idxString < 0 {
		t.Fatalf("did not find nested attributes in output:\n%s", output)
	}
	if idxList > idxString {
		t.Errorf("expected list before string, but got:\n%s", output)
	}
}

func TestSortLocalsBlockEmpty(t *testing.T) {
	const hclInput = `
locals {
}
`

	file, err := hclsort.ParseHCLContent([]byte(hclInput), "test.tf")
	if err != nil {
		t.Fatalf("ParseHCLContent failed: %v", err)
	}

	sortedFile := hclsort.ProcessAndSortBlocks(file, map[string]bool{}, hclsort.SortOptions{LocalsDepth: 1})
	output := string(hclsort.FormatHCLBytes(sortedFile))

	if !strings.Contains(output, "locals {") {
		t.Errorf("expected an empty locals block to survive unchanged, but got:\n%s", output)
	}
}

func TestProcessAndSortBlocksEmptyFile(t *testing.T) {
	file, err := hclsort.ParseHCLContent([]byte(""), "test.tf")
	if err != nil {
		t.Fatalf("ParseHCLContent failed: %v", err)
	}

	sortedFile := hclsort.ProcessAndSortBlocks(
		file,
		map[string]bool{"variable": true},
		hclsort.SortOptions{LocalsDepth: 1},
	)
	output := string(hclsort.FormatHCLBytes(sortedFile))

	if strings.TrimSpace(output) != "" {
		t.Errorf("expected an empty file to stay empty, but got:\n%s", output)
	}
}

func TestSortRequiredProvidersInBlockSkipsOtherNestedBlocks(t *testing.T) {
	const hclInput = `
terraform {
  backend "s3" {
    bucket = "my-state"
  }
  required_providers {
    z = { source = "provider/z" }
    a = { source = "provider/a" }
  }
}
`

	file, err := hclsort.ParseHCLContent([]byte(hclInput), "testfile.tf")
	if err != nil {
		t.Fatalf("ParseHCLContent failed: %v", err)
	}

	sortedFile := hclsort.ProcessAndSortBlocks(file, map[string]bool{}, hclsort.SortOptions{LocalsDepth: 1})
	output := string(hclsort.FormatHCLBytes(sortedFile))

	if !strings.Contains(output, `backend "s3"`) {
		t.Fatalf("expected the backend block to survive untouched, but got:\n%s", output)
	}

	idxA := strings.Index(output, "a =")
	idxZ := strings.Index(output, "z =")
	if idxA < 0 || idxZ < 0 {
		t.Fatalf("did not find both providers in output:\n%s", output)
	}
	if idxA > idxZ {
		t.Errorf("expected provider “a” to appear before “z”,\noutput was:\n%s", output)
	}
}

// TestProcessAndSortBlocksSectionBanners covers the top-level counterpart
// to reorderBodyAttributes' section grouping: a floating comment above a
// group of variable blocks keeps that group sorted beneath it, and two
// such groups stay in their original relative order and never merge.
func TestProcessAndSortBlocksSectionBanners(t *testing.T) {
	const hclInput = `
# ---- Networking ----

variable "zeta_net" {
  description = "z"
}

variable "alpha_net" {
  description = "a"
}

# ---- Compute ----

variable "zulu_cpu" {
  description = "z"
}

variable "alpha_cpu" {
  description = "a"
}
`
	const want = `
# ---- Networking ----

variable "alpha_net" {
  description = "a"
}

variable "zeta_net" {
  description = "z"
}

# ---- Compute ----

variable "alpha_cpu" {
  description = "a"
}

variable "zulu_cpu" {
  description = "z"
}
`

	file, err := hclsort.ParseHCLContent([]byte(hclInput), "testfile.tf")
	if err != nil {
		t.Fatalf("ParseHCLContent failed: %v", err)
	}

	sortedFile := hclsort.ProcessAndSortBlocks(
		file,
		map[string]bool{"variable": true},
		hclsort.SortOptions{LocalsDepth: 1},
	)
	output := string(hclsort.FormatHCLBytes(sortedFile))

	if diff := cmp.Diff(want, output); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
}

func TestIngestorSortsDataBlocks(t *testing.T) {
	t.Parallel()

	const input = `# First section

# Describes data z.a
data "z" "a" {
  z = 1
  a = 2
}

variable "z" {}

resource "fixed" "one" {}

data "malformed" {}

output "a" {}

data "a" "z" {}

# First declaration of data a.a
data "a" "a" {}

# Second declaration of data a.a
data "a" "a" {}

# Second section

data "b" "z" {}

data "a" "start" {}
`
	const want = `# First section

# First declaration of data a.a
data "a" "a" {}

resource "fixed" "one" {}

data "malformed" {}

# Second declaration of data a.a
data "a" "a" {}

data "a" "z" {}

# Describes data z.a
data "z" "a" {
  z = 1
  a = 2
}

output "a" {}

variable "z" {}

# Second section

data "a" "start" {}

data "b" "z" {}
`
	for _, sortAttributes := range []bool{false, true} {
		t.Run(fmt.Sprintf("sort attributes=%t", sortAttributes), func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "data.tf")
			if err := os.WriteFile(path, []byte(input), 0600); err != nil {
				t.Fatal(err)
			}
			ingestor := hclsort.NewIngestor()
			ingestor.Options.AttributeBlocks = map[string]bool{"data": sortAttributes}
			expected := want
			if sortAttributes {
				expected = strings.Replace(want, "  z = 1\n  a = 2", "  a = 2\n  z = 1", 1)
			}
			for range 2 {
				if err := ingestor.Parse(path, "", false, false); err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if diff := cmp.Diff(expected, string(got)); diff != "" {
					t.Fatalf("unexpected output (-want +got):\n%s", diff)
				}
			}
		})
	}
}

func testsFromFixtures(t *testing.T, testNames []string) map[string]struct {
	hclInput string
	want     string
} {
	t.Helper()
	tests := make(map[string]struct {
		hclInput string
		want     string
	})

	for _, testName := range testNames {
		hclInputPath := filepath.Join("testdata", "fixtures", fmt.Sprintf("%s_input.tf", testName))
		wantPath := filepath.Join("testdata", "fixtures", fmt.Sprintf("%s_expected.tf", testName))

		hclInput, err := os.ReadFile(hclInputPath)
		if err != nil {
			t.Fatalf("Failed to read input file %s: %v", hclInputPath, err)
		}

		want, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("Failed to read expected output file %s: %v", wantPath, err)
		}

		tests[testName] = struct {
			hclInput string
			want     string
		}{
			hclInput: string(hclInput),
			want:     string(want),
		}
	}

	return tests
}

// fixtureOptions holds the options of fixtures that need other than the
// defaults.
func fixtureOptions(name string) hclsort.SortOptions {
	switch name {
	case "nested_locals":
		return hclsort.SortOptions{LocalsDepth: 2}
	case "block_attributes":
		return hclsort.SortOptions{LocalsDepth: 1, AttributeBlocks: map[string]bool{"resource": true}}
	}
	return hclsort.SortOptions{LocalsDepth: 1}
}

func sortString(t *testing.T, input string, opts hclsort.SortOptions) string {
	t.Helper()
	file, err := hclsort.ParseHCLContent([]byte(input), "test.tf")
	if err != nil {
		t.Fatalf("ParseHCLContent failed: %v", err)
	}
	return string(hclsort.FormatHCLBytes(hclsort.ProcessAndSortBlocks(file, map[string]bool{}, opts)))
}

func TestProcessAndSortBlocksSingleLineBlock(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"locals":             "locals { region = \"eu-west-1\" }\n",
		"locals with a map":  "locals { tags = {\n  b = 1\n  a = 2\n} }\n",
		"required_providers": "terraform {\n  required_providers { aws = { source = \"hashicorp/aws\" } }\n}\n",
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			file, err := hclsort.ParseHCLContent([]byte(src), "test.tf")
			if err != nil {
				t.Fatalf("ParseHCLContent failed: %v", err)
			}
			ingestor := hclsort.NewIngestor()
			got := string(hclsort.FormatHCLBytes(
				hclsort.ProcessAndSortBlocks(file, ingestor.AllowedBlocks, ingestor.Options)))
			if diff := cmp.Diff(src, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSortLocalsNested(t *testing.T) {
	t.Parallel()

	const input = `locals {
  # lead comment
  teams = {
    payments = { # second team
      owner       = "example"
      cost_center = "cc-2"
    }
    analytics = { # first team
      owner = "example"
      cost_center = {
        z = 1
        a = 2
      }
    }
  }
}
`
	tests := map[string]struct {
		depth int
		want  string
	}{
		"depth 1 leaves nested maps alone": {depth: 1, want: input},
		"depth 2 sorts entry keys only": {depth: 2, want: `locals {
  # lead comment
  teams = {
    analytics = { # first team
      owner = "example"
      cost_center = {
        z = 1
        a = 2
      }
    }
    payments = { # second team
      owner       = "example"
      cost_center = "cc-2"
    }
  }
}
`},
		"depth 3 keeps brace comments on their line": {depth: 3, want: `locals {
  # lead comment
  teams = {
    analytics = { # first team
      cost_center = {
        z = 1
        a = 2
      }
      owner = "example"
    }
    payments = { # second team
      cost_center = "cc-2"
      owner       = "example"
    }
  }
}
`},
		"depth 0 sorts all levels": {depth: 0, want: `locals {
  # lead comment
  teams = {
    analytics = { # first team
      cost_center = {
        a = 2
        z = 1
      }
      owner = "example"
    }
    payments = { # second team
      cost_center = "cc-2"
      owner       = "example"
    }
  }
}
`},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			opts := hclsort.SortOptions{LocalsDepth: tc.depth}
			got := sortString(t, input, opts)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(got, sortString(t, got, opts)); diff != "" {
				t.Errorf("second run changed the output (-first +second):\n%s", diff)
			}
		})
	}
}

func TestProcessFixtures(t *testing.T) {
	t.Parallel()

	tests := testsFromFixtures(t, []string{
		"block_attributes",
		"block_comments",
		"comments",
		"nested_locals",
		"unchanged",
	})
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			file, err := hclsort.ParseHCLContent([]byte(tc.hclInput), "test.tf")
			if err != nil {
				t.Fatalf("ParseHCLContent failed: %v", err)
			}
			sortedFile := hclsort.ProcessAndSortBlocks(file, map[string]bool{}, fixtureOptions(name))
			got := string(hclsort.FormatHCLBytes(sortedFile))

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("expected output to match expected output, but got:\n%s", diff)
			}
			if diff := cmp.Diff(got, sortString(t, got, fixtureOptions(name))); diff != "" {
				t.Errorf("second run changed the output (-first +second):\n%s", diff)
			}
		})
	}
}

func TestProcessAndSortBlocksKeepsTopLevelAttributes(t *testing.T) {
	t.Parallel()

	const terragrunt = `# Shared settings
include "root" {
  path = find_in_parent_folders()
}

skip            = false
prevent_destroy = true

locals {
  region = "eu-west-1"
  env    = "prod"
}

inputs = {
  name = "app"
  env  = local.env
}
`
	const variables = `variable "b" {}
first = 1

variable "a" {}

/* banner */
second = 2
output "c" {}
third = 3
`
	tests := map[string]struct{ src, want string }{
		"terragrunt file": {
			src: terragrunt,
			want: strings.Replace(terragrunt, `  region = "eu-west-1"
  env    = "prod"
`, `  env    = "prod"
  region = "eu-west-1"
`, 1),
		},
		"attributes between sorted blocks": {
			src: variables,
			// A comment starts a section, blocks are only sorted within it.
			want: `first = 1

variable "a" {}

variable "b" {}

/* banner */
second = 2

third = 3

output "c" {}
`,
		},
		"attributes only": {
			src:  "b = 1\na = 2\n\n# last\nc = 3\n",
			want: "b = 1\na = 2\n\n# last\nc = 3\n",
		},
	}
	sortVariables := func(src string) string {
		file, err := hclsort.ParseHCLContent([]byte(src), "test.hcl")
		if err != nil {
			t.Fatalf("ParseHCLContent failed: %v", err)
		}
		ingestor := hclsort.NewIngestor()
		return string(hclsort.FormatHCLBytes(
			hclsort.ProcessAndSortBlocks(file, ingestor.AllowedBlocks, ingestor.Options)))
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := sortVariables(tc.src)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(got, sortVariables(got)); diff != "" {
				t.Errorf("second run changed the output (-first +second):\n%s", diff)
			}
		})
	}
}

func TestProcessAndSortBlocksOpeningLine(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ src, want string }{
		"resource": {
			src: `resource "x" "y" { # tfsec:ignore:foo
  name   = "a"
  bucket = "b"

  rule { // rule
    to   = 1
    from = 2
  }
}
`,
			want: `resource "x" "y" { # tfsec:ignore:foo
  bucket = "b"
  name   = "a"

  rule { // rule
    from = 2
    to   = 1
  }
}
`,
		},
		"resource with a nested block first": {
			src: `resource "x" "y" { # note
  rule {}
  name   = "a"
  bucket = "b"
}
`,
			want: `resource "x" "y" { # note
  rule {}
  bucket = "b"
  name   = "a"
}
`,
		},
		"resource with a block comment": {
			src: `resource "x" "y" { /* note */
  name = "a"

  # about bucket

  bucket = "b"
}
`,
			want: `resource "x" "y" { /* note */
  # about bucket

  bucket = "b"
  name   = "a"
}
`,
		},
		"locals": {
			src: `locals { # note
  name = "a"
  # about bucket
  bucket = "b"
}
`,
			want: `locals { # note
  # about bucket
  bucket = "b"
  name   = "a"
}
`,
		},
		"locals with a comment for each attribute": {
			src: `locals {
  # about name
  name = "a"
  # about bucket
  bucket = "b"
}
`,
			want: `locals {
  # about bucket
  bucket = "b"

  # about name
  name = "a"
}
`,
		},
		"required_providers": {
			src: `terraform {
  required_providers { # note
    b = {}
    # about a
    a = {}
  }
}
`,
			want: `terraform {
  required_providers { # note
    # about a
    a = {}
    b = {}
  }
}
`,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			file, err := hclsort.ParseHCLContent([]byte(tc.src), "test.tf")
			if err != nil {
				t.Fatalf("ParseHCLContent failed: %v", err)
			}
			ingestor := hclsort.NewIngestor()
			ingestor.Options.AttributeBlocks = map[string]bool{"resource": true}
			got := string(hclsort.FormatHCLBytes(
				hclsort.ProcessAndSortBlocks(file, ingestor.AllowedBlocks, ingestor.Options)))
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}
