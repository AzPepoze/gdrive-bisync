package api

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const desktopClientJSON = `{"installed":{"client_id":"client-id","project_id":"test-project","client_secret":"client-secret","auth_uri":"https://accounts.example.test/auth","token_uri":"https://accounts.example.test/token","redirect_uris":["http://localhost"]}}`

func TestParseClientFileAcceptsDesktopClient(t *testing.T) {
	client, err := ParseClientFile([]byte(desktopClientJSON))
	if err != nil {
		t.Fatalf("desktop client refused: %v", err)
	}
	if client.ClientID != "client-id" || client.ProjectID != "test-project" {
		t.Fatalf("client = %+v", client)
	}
}

func TestParseClientFileRejectsWebClient(t *testing.T) {
	_, err := ParseClientFile([]byte(`{"web":{"client_id":"web-id","client_secret":"web-secret"}}`))
	if !errors.Is(err, ErrWebClient) {
		t.Fatalf("err = %v, want ErrWebClient", err)
	}
}

func TestParseClientFileRejectsOtherFiles(t *testing.T) {
	cases := map[string]string{
		"token file":      `{"type":"authorized_user","client_id":"id","client_secret":"secret","refresh_token":"token"}`,
		"text":            "hello",
		"empty":           "",
		"empty client id": `{"installed":{"client_id":"","client_secret":"secret"}}`,
		"empty secret":    `{"installed":{"client_id":"id","client_secret":""}}`,
	}
	for name, content := range cases {
		if _, err := ParseClientFile([]byte(content)); !errors.Is(err, ErrNotClientFile) {
			t.Errorf("%s: err = %v, want ErrNotClientFile", name, err)
		}
	}
}

func TestReadClientFileRefusesFilesOverTheLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", maxClientFileSize+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadClientFile(path); !errors.Is(err, ErrNotClientFile) {
		t.Fatalf("err = %v, want ErrNotClientFile", err)
	}
}

func TestReadClientFileReadsDesktopClient(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile(path, []byte(desktopClientJSON), 0600); err != nil {
		t.Fatal(err)
	}
	client, err := ReadClientFile(path)
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	if client.ClientID != "client-id" || string(client.Content) != desktopClientJSON {
		t.Fatalf("client = %+v", client)
	}
}

func TestReadClientFileReturnsMissingFileError(t *testing.T) {
	_, err := ReadClientFile(filepath.Join(t.TempDir(), "missing.json"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want os.ErrNotExist", err)
	}
}
