package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ============================
// Types
// ============================

type Checker struct {
	client    *http.Client
	url       string
	statePath string
	current   string
	clock     func() time.Time

	mu    sync.Mutex
	state State
}

type releaseResponse struct {
	TagName     string    `json:"tag_name"`
	PublishedAt time.Time `json:"published_at"`
}

// ============================
// Checker
// ============================

func NewChecker(statePath string) *Checker {
	return newChecker(statePath, latestReleaseURL, Version, &http.Client{}, time.Now)
}

func newChecker(statePath string, url string, current string, client *http.Client, clock func() time.Time) *Checker {
	return &Checker{
		client:    client,
		url:       url,
		statePath: statePath,
		current:   current,
		clock:     clock,
		state:     loadState(statePath),
	}
}

// Check fetches the latest release. A failed check leaves the stored State unchanged.
func (checker *Checker) Check(ctx context.Context) error {
	if _, ok := parseVersion(checker.current); !ok {
		return nil
	}
	release, err := checker.fetchLatest(ctx)
	if err != nil {
		return err
	}
	if _, ok := parseVersion(release.TagName); !ok {
		return fmt.Errorf("latest release tag %q is not a version", release.TagName)
	}
	if release.PublishedAt.IsZero() {
		return errors.New("latest release has no published_at")
	}
	return checker.store(State{
		Latest:      release.TagName,
		PublishedAt: release.PublishedAt,
		CheckedAt:   checker.clock(),
	})
}

func (checker *Checker) State() State {
	checker.mu.Lock()
	defer checker.mu.Unlock()
	return checker.state
}

func (checker *Checker) Outdated() bool {
	return checker.State().Outdated(checker.current)
}

func (checker *Checker) Blocked() bool {
	return checker.State().Blocked(checker.current, checker.clock())
}

// ============================
// Helpers
// ============================

func (checker *Checker) fetchLatest(ctx context.Context) (releaseResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, checker.url, nil)
	if err != nil {
		return releaseResponse{}, err
	}
	request.Header.Set("User-Agent", "gdrive-bisync")
	request.Header.Set("Accept", "application/vnd.github+json")

	response, err := checker.client.Do(request)
	if err != nil {
		return releaseResponse{}, fmt.Errorf("check latest release: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return releaseResponse{}, fmt.Errorf("check latest release: unexpected status %s", response.Status)
	}

	var release releaseResponse
	if err := json.NewDecoder(response.Body).Decode(&release); err != nil {
		return releaseResponse{}, fmt.Errorf("parse latest release: %w", err)
	}
	return release, nil
}

func (checker *Checker) store(state State) error {
	checker.mu.Lock()
	defer checker.mu.Unlock()
	checker.state = state
	return saveState(checker.statePath, state)
}

func loadState(path string) State {
	content, err := os.ReadFile(path)
	if err != nil {
		return State{}
	}
	var state State
	if err := json.Unmarshal(content, &state); err != nil {
		return State{}
	}
	return state
}

func saveState(path string, state State) error {
	encoded, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode update state: %w", err)
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0755); err != nil {
		return fmt.Errorf("create update state folder: %w", err)
	}
	temp, err := os.CreateTemp(directory, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create update state file: %w", err)
	}
	tempPath := temp.Name()
	if err := writeTempFile(temp, encoded); err != nil {
		_ = os.Remove(tempPath)
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("replace update state file: %w", err)
	}
	return nil
}

func writeTempFile(file *os.File, content []byte) error {
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return fmt.Errorf("set update state permissions: %w", err)
	}
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		return fmt.Errorf("write update state: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close update state: %w", err)
	}
	return nil
}
