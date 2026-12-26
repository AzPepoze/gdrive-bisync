package drives

import (
	"os"
	"path/filepath"

	"gdrive-bisync/internal/appstate"
)

// ============================
// Config
// ============================

// MainID marks the first drive and account. They keep the file locations from before
// several drives were supported, so an old setup works without moving files.
const MainID = "main"

const (
	appFolder        = "gdrive-bisync"
	mainFolder       = "config"
	drivesFolder     = "drives"
	accountsFolder   = "accounts"
	runtimeFolder    = "runtime"
	registryFileName = "drives.json"
	configFileName   = "config.json"
	tokenFileName    = "token.json"
	clientFileName   = "credentials.json"
)

// ============================
// Types
// ============================

// Locations are the folders that hold everything the program saves.
type Locations struct {
	Settings string
	Main     string
	State    string
}

type DrivePaths struct {
	ConfigFile string
	Runtime    appstate.Paths
}

type AccountPaths struct {
	ClientFile string
	TokenFile  string
}

// ============================
// Main logic
// ============================

func DefaultLocations() (Locations, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Locations{}, err
	}
	state, err := os.UserConfigDir()
	if err != nil {
		return Locations{}, err
	}
	settings := filepath.Join(home, ".config", appFolder)
	return Locations{
		Settings: settings,
		Main:     mainSettingsFolder(settings),
		State:    filepath.Join(state, appFolder),
	}, nil
}

// mainSettingsFolder also finds a "config" folder in the working directory, which older versions used.
func mainSettingsFolder(settings string) string {
	userFolder := filepath.Join(settings, mainFolder)
	if isFolder(userFolder) || !isFile(filepath.Join(mainFolder, configFileName)) {
		return userFolder
	}
	return mainFolder
}

func (locations Locations) registryFile() string {
	return filepath.Join(locations.Settings, registryFileName)
}

func (locations Locations) Drive(id string) DrivePaths {
	if id == MainID {
		return DrivePaths{
			ConfigFile: filepath.Join(locations.Main, configFileName),
			Runtime:    appstate.PathsIn(filepath.Join(locations.State, runtimeFolder)),
		}
	}
	return DrivePaths{
		ConfigFile: filepath.Join(locations.Settings, drivesFolder, id, configFileName),
		Runtime:    appstate.PathsIn(filepath.Join(locations.State, drivesFolder, id, runtimeFolder)),
	}
}

func (locations Locations) Account(id string) AccountPaths {
	folder := filepath.Join(locations.Settings, accountsFolder, id)
	if id == MainID {
		folder = locations.Main
	}
	return AccountPaths{
		ClientFile: filepath.Join(folder, clientFileName),
		TokenFile:  filepath.Join(folder, tokenFileName),
	}
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
