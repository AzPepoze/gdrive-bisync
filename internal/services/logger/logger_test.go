package logger

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCategoryColorIsStableAndDynamic(t *testing.T) {
	first := categoryColor("SYNC")
	if second := categoryColor("SYNC"); second != first {
		t.Fatalf("category color changed: %d != %d", second, first)
	}
	if first < 16 || first > 231 {
		t.Fatalf("category color outside terminal cube: %d", first)
	}
	if categoryColor("DRIVE") == first && categoryColor("STORE") == first {
		t.Fatal("unexpected three-way category color collision")
	}
}

func TestEventSinkReceivesDynamicCategoryAndFields(t *testing.T) {
	var category string
	var fields map[string]any
	SetEventSink(func(_ string, receivedCategory string, _ string, receivedFields map[string]any) {
		category = receivedCategory
		fields = receivedFields
	})
	defer SetEventSink(nil)
	InfoCategory("custom-category", "operation", "path", "file.txt")
	if category != "CUSTOM-CATEGORY" || fields["path"] != "file.txt" {
		t.Fatalf("sink category=%q fields=%v", category, fields)
	}
}

func useLogDirectory(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	previous := logDirectory
	logDirectory = func() string { return dir }
	t.Cleanup(func() {
		logDirectory = previous
		Close()
	})
	return dir
}

func captureOutput(t *testing.T, stream **os.File) func() string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("create pipe: %v", err)
	}
	previous := *stream
	*stream = writer
	t.Cleanup(func() { *stream = previous })
	return func() string {
		*stream = previous
		_ = writer.Close()
		output, _ := io.ReadAll(reader)
		_ = reader.Close()
		return string(output)
	}
}

func TestInitOpensLogFileWhenCalledAgainWithLogs(t *testing.T) {
	dir := useLogDirectory(t)
	Init(false)
	Init(true)

	files, err := filepath.Glob(filepath.Join(dir, "sync-*.log"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one log file, got %v (err=%v)", files, err)
	}
}

func TestErrorIsShownOnStderrWhenLogsAreHidden(t *testing.T) {
	useLogDirectory(t)
	stdout := captureOutput(t, &os.Stdout)
	stderr := captureOutput(t, &os.Stderr)

	Init(false)
	Info("routine info")
	Error("disk full")
	stdoutText := stdout()
	stderrText := stderr()

	if !strings.Contains(stderrText, "disk full") {
		t.Fatalf("error missing from stderr: %q", stderrText)
	}
	if strings.Contains(stdoutText, "routine info") || strings.Contains(stdoutText, "disk full") {
		t.Fatalf("hidden logs printed to stdout: %q", stdoutText)
	}
}

func TestSilenceConsolePrintsNothingUntilInitAgain(t *testing.T) {
	useLogDirectory(t)
	Init(true)
	stdout := captureOutput(t, &os.Stdout)
	stderr := captureOutput(t, &os.Stderr)

	SilenceConsole()
	Info("info line")
	Warn("warn line")
	Error("error line")
	UpdateStatus("scanning a folder")
	silencedStdout := stdout()
	silencedStderr := stderr()
	if silencedStdout != "" || silencedStderr != "" {
		t.Fatalf("silenced console printed stdout=%q stderr=%q", silencedStdout, silencedStderr)
	}

	stdout = captureOutput(t, &os.Stdout)
	Init(true)
	Info("back on")
	if out := stdout(); !strings.Contains(out, "back on") {
		t.Fatalf("console did not come back after Init: %q", out)
	}
}
