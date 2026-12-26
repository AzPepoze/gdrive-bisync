package api

import (
	"encoding/json"
	"errors"
	"os"
)

// ============================
// Config
// ============================

const maxClientFileSize = 64 * 1024

var (
	ErrNotClientFile = errors.New("this is not a Google client file. Download the JSON of a \"Desktop app\" client")
	ErrWebClient     = errors.New("this client is for a web app. Create one with the type \"Desktop app\"")
)

// ============================
// Types
// ============================

type ClientFile struct {
	Content   []byte
	ClientID  string
	ProjectID string
}

type clientFileJSON struct {
	Installed *clientFileDetails `json:"installed"`
	Web       *clientFileDetails `json:"web"`
}

type clientFileDetails struct {
	ClientID     string `json:"client_id"`
	ProjectID    string `json:"project_id"`
	ClientSecret string `json:"client_secret"`
}

// ============================
// Main logic
// ============================

// ReadClientFile refuses big files before reading them whole, since a client file is small.
func ReadClientFile(path string) (ClientFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return ClientFile{}, err
	}
	if info.Size() > maxClientFileSize {
		return ClientFile{}, ErrNotClientFile
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return ClientFile{}, err
	}
	return ParseClientFile(content)
}

func ParseClientFile(content []byte) (ClientFile, error) {
	var parsed clientFileJSON
	if err := json.Unmarshal(content, &parsed); err != nil {
		return ClientFile{}, ErrNotClientFile
	}
	if parsed.Installed == nil {
		if parsed.Web != nil {
			return ClientFile{}, ErrWebClient
		}
		return ClientFile{}, ErrNotClientFile
	}
	details := parsed.Installed
	if details.ClientID == "" || details.ClientSecret == "" {
		return ClientFile{}, ErrNotClientFile
	}
	return ClientFile{Content: content, ClientID: details.ClientID, ProjectID: details.ProjectID}, nil
}
