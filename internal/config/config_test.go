package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestValidateRejectsUnsafeRuntimeValues(t *testing.T) {
	config := DefaultConfig
	config.MaxConcurrentDownloads = 0
	if err := config.Validate(); err == nil {
		t.Fatal("expected zero download concurrency to fail validation")
	}

	config = DefaultConfig
	config.MaxDeletionPercent = 101
	if err := config.Validate(); err == nil {
		t.Fatal("expected deletion percentage above 100 to fail validation")
	}

	config = DefaultConfig
	config.NotificationCooldownMs = -1
	if err := config.Validate(); err == nil {
		t.Fatal("expected negative notification cooldown to fail validation")
	}
}

func TestDefaultIgnoreSkipsDependencyAndCacheFolders(t *testing.T) {
	var expressions []*regexp.Regexp
	for _, pattern := range DefaultConfig.Ignore {
		expressions = append(expressions, regexp.MustCompile(pattern))
	}

	for _, path := range []string{
		"project/.venv/lib/python3.14/site-packages/torch/lib/libtorch_cpu.so",
		"project/__pycache__/main.cpython-314.pyc",
		"project/.pytest_cache/v/cache/lastfailed",
		"app/node_modules/react/index.js",
	} {
		if !matchesAny(expressions, path) {
			t.Errorf("expected %q to be ignored", path)
		}
	}
	if matchesAny(expressions, "project/src/venvs.txt") {
		t.Error("expected a file named like a cache to stay synced")
	}
}

func matchesAny(expressions []*regexp.Regexp, path string) bool {
	for _, expression := range expressions {
		if expression.MatchString(path) {
			return true
		}
	}
	return false
}

func TestLoadAddsLocalSafetyFilesToIgnoreSet(t *testing.T) {
	config, err := Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		".gdrive-bisync-backups/state.bak",
		"folder/.gdrive-download-123.partial",
	} {
		matched := false
		for _, expression := range config.IgnoreRegexps {
			if expression.MatchString(path) {
				matched = true
				break
			}
		}
		if !matched {
			t.Fatalf("expected %q to be ignored", path)
		}
	}
}

func TestUpdateKeepsOtherSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	original := `{"MAX_RETRIES": 7, "ignore": ["^mine$"], "SOMETHING_NEW": {"a": 1}}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Update(path, map[string]any{KeyPeriodicSyncIntervalMs: 5000}); err != nil {
		t.Fatal(err)
	}
	config, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if config.PeriodicSyncIntervalMs != 5000 || config.MaxRetries != 7 || config.Ignore[0] != "^mine$" {
		t.Fatalf("unexpected settings: %+v", config)
	}
	content, _ := os.ReadFile(path)
	if !strings.Contains(string(content), "SOMETHING_NEW") || strings.Contains(string(content), "MAX_DELETIONS_PER_SYNC") {
		t.Fatalf("only the changed key may differ, got %s", content)
	}
}

func TestUpdateRefusesInvalidSettingsAndKeepsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := Update(path, map[string]any{KeyMaxDeletionPercent: 10}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	if err := Update(path, map[string]any{KeyMaxDeletionPercent: 101}); err == nil {
		t.Fatal("expected an invalid percentage to be refused")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatalf("file changed to %s", after)
	}
}
