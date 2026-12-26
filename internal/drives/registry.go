package drives

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/utils"
)

// ============================
// Config
// ============================

const (
	defaultDriveName             = "My Drive"
	registryFileMode os.FileMode = 0600
)

var (
	ErrUnknownDrive = errors.New("there is no drive with this name")
	ErrNameTaken    = errors.New("another drive already has this name")
	ErrNameEmpty    = errors.New("the drive needs a name")
	ErrOverlap      = errors.New("this folder is inside, or contains, a folder that another drive syncs")
)

// ============================
// Types
// ============================

type Drive struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AccountID string `json:"account"`
	// RemotePath is only shown to the user; the settings hold the folder's ID.
	RemotePath string `json:"folder,omitempty"`
}

type Account struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

type NewDrive struct {
	Name           string
	AccountID      string
	RemoteFolderID string
	RemotePath     string
	LocalPath      string
}

type Registry struct {
	Drives   []Drive   `json:"drives"`
	Accounts []Account `json:"accounts"`

	locations Locations
}

// ============================
// Loading and saving
// ============================

func Load(locations Locations) (*Registry, error) {
	content, err := os.ReadFile(locations.registryFile())
	if errors.Is(err, os.ErrNotExist) {
		return registryFromOldSetup(locations), nil
	}
	if err != nil {
		return nil, err
	}
	registry := &Registry{locations: locations}
	if err := json.Unmarshal(content, registry); err != nil {
		return nil, fmt.Errorf("read %s: %w", locations.registryFile(), err)
	}
	return registry, nil
}

func registryFromOldSetup(locations Locations) *Registry {
	registry := &Registry{locations: locations}
	if !isFile(locations.Account(MainID).TokenFile) {
		return registry
	}
	registry.Accounts = []Account{{ID: MainID}}
	registry.Drives = []Drive{{ID: MainID, Name: defaultDriveName, AccountID: MainID}}
	return registry
}

func (registry *Registry) save() error {
	content, err := json.MarshalIndent(registry, "", "  ")
	if err != nil {
		return err
	}
	return utils.WriteFileAtomic(registry.locations.registryFile(), content, registryFileMode)
}

// ============================
// Drives
// ============================

func (registry *Registry) DrivePaths(id string) DrivePaths {
	return registry.locations.Drive(id)
}

func (registry *Registry) AccountPaths(id string) AccountPaths {
	return registry.locations.Account(id)
}

// Find accepts a drive's name or ID. An empty name means the first drive.
func (registry *Registry) Find(name string) (Drive, error) {
	if name == "" && len(registry.Drives) > 0 {
		return registry.Drives[0], nil
	}
	for _, drive := range registry.Drives {
		if drive.ID == name || strings.EqualFold(drive.Name, name) {
			return drive, nil
		}
	}
	return Drive{}, fmt.Errorf("%w: %q", ErrUnknownDrive, name)
}

// AddDrive saves the drive's settings first and lists it last, so a listed drive is always complete.
func (registry *Registry) AddDrive(request NewDrive) (Drive, error) {
	name := strings.TrimSpace(request.Name)
	if err := registry.checkName(name, ""); err != nil {
		return Drive{}, err
	}
	if err := registry.CheckLocalPath(request.LocalPath, ""); err != nil {
		return Drive{}, err
	}
	drive := Drive{ID: registry.freeDriveID(), Name: name, AccountID: request.AccountID, RemotePath: request.RemotePath}
	if err := registry.saveFolders(drive.ID, request); err != nil {
		return Drive{}, err
	}
	registry.Drives = append(registry.Drives, drive)
	return drive, registry.save()
}

// AddMainDrive lists the first drive with the settings that its file already has, for setups without the setup screens.
func (registry *Registry) AddMainDrive() error {
	if len(registry.Drives) > 0 {
		return nil
	}
	registry.Drives = []Drive{{ID: MainID, Name: defaultDriveName, AccountID: MainID}}
	return registry.save()
}

// ChangeFolders gives a stopped drive another pair of folders. The next sync compares them like new ones and deletes nothing.
func (registry *Registry) ChangeFolders(id string, request NewDrive) error {
	index := registry.driveIndex(id)
	if index < 0 {
		return ErrUnknownDrive
	}
	if err := registry.CheckLocalPath(request.LocalPath, id); err != nil {
		return err
	}
	if err := registry.saveFolders(id, request); err != nil {
		return err
	}
	registry.Drives[index].RemotePath = request.RemotePath
	return registry.save()
}

// saveFolders forgets the old sync state first: old state with new folders would look like deleted files.
func (registry *Registry) saveFolders(id string, request NewDrive) error {
	if err := ForgetSyncState(request.LocalPath); err != nil {
		return err
	}
	return config.Update(registry.DrivePaths(id).ConfigFile, map[string]any{
		config.KeyLocalSyncPath:  request.LocalPath,
		config.KeyRemoteFolderID: request.RemoteFolderID,
	})
}

func (registry *Registry) RenameDrive(id, name string) error {
	name = strings.TrimSpace(name)
	if err := registry.checkName(name, id); err != nil {
		return err
	}
	index := registry.driveIndex(id)
	if index < 0 {
		return ErrUnknownDrive
	}
	registry.Drives[index].Name = name
	return registry.save()
}

// RemoveDrive forgets the drive and its settings. Its synced files stay on the computer and on Drive.
func (registry *Registry) RemoveDrive(id string) error {
	index := registry.driveIndex(id)
	if index < 0 {
		return ErrUnknownDrive
	}
	registry.Drives = slices.Delete(registry.Drives, index, index+1)
	if err := registry.save(); err != nil {
		return err
	}
	paths := registry.DrivePaths(id)
	return errors.Join(removeIfPresent(paths.ConfigFile), removeIfPresent(paths.Runtime.PauseFile))
}

func (registry *Registry) driveIndex(id string) int {
	return slices.IndexFunc(registry.Drives, func(drive Drive) bool { return drive.ID == id })
}

func (registry *Registry) checkName(name, ownID string) error {
	if name == "" {
		return ErrNameEmpty
	}
	for _, drive := range registry.Drives {
		if drive.ID != ownID && (strings.EqualFold(drive.Name, name) || drive.ID == name) {
			return ErrNameTaken
		}
	}
	return nil
}

// FreeName adds a number to a name that is already taken.
func (registry *Registry) FreeName(wanted string) string {
	name := wanted
	for number := 2; errors.Is(registry.checkName(name, ""), ErrNameTaken); number++ {
		name = fmt.Sprintf("%s %d", wanted, number)
	}
	return name
}

func (registry *Registry) freeDriveID() string {
	taken := func(id string) bool {
		return registry.driveIndex(id) >= 0 || isFile(registry.DrivePaths(id).ConfigFile)
	}
	return firstFreeID("drive", taken)
}

// ============================
// Accounts
// ============================

// NewAccountID returns an unused ID. The account is listed by SaveAccount after signing in.
func (registry *Registry) NewAccountID() string {
	taken := func(id string) bool {
		return registry.accountIndex(id) >= 0 || isFile(registry.AccountPaths(id).TokenFile)
	}
	return firstFreeID("account", taken)
}

// AccountIDFor returns the account with this email address, or an unused ID.
func (registry *Registry) AccountIDFor(email string) string {
	for _, account := range registry.Accounts {
		if email != "" && strings.EqualFold(account.Email, email) {
			return account.ID
		}
	}
	return registry.NewAccountID()
}

// Email is empty for an account from before email addresses were saved.
func (registry *Registry) Email(accountID string) string {
	if index := registry.accountIndex(accountID); index >= 0 {
		return registry.Accounts[index].Email
	}
	return ""
}

func (registry *Registry) SaveAccount(account Account) error {
	if index := registry.accountIndex(account.ID); index >= 0 {
		registry.Accounts[index] = account
	} else {
		registry.Accounts = append(registry.Accounts, account)
	}
	return registry.save()
}

func (registry *Registry) accountIndex(id string) int {
	return slices.IndexFunc(registry.Accounts, func(account Account) bool { return account.ID == id })
}

func firstFreeID(prefix string, taken func(id string) bool) string {
	if !taken(MainID) {
		return MainID
	}
	for number := 2; ; number++ {
		id := fmt.Sprintf("%s-%d", prefix, number)
		if !taken(id) {
			return id
		}
	}
}
