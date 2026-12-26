package types

import "time"

type DriveFile struct {
	ID           string
	Name         string
	Path         string
	ModifiedTime time.Time
	MD5Checksum  string
	IsDirectory  bool
	Unsyncable   bool
	HasDuplicate bool
	// CaseConflict marks an item whose path differs from another one only in upper and lower case.
	// A computer that ignores case can store only one of them. Each sync decides this again.
	CaseConflict bool
}

type DriveFileMap map[string]*DriveFile

// Merge keeps one entry per path, because Drive allows several items with the same name.
func (files DriveFileMap) Merge(path string, entry *DriveFile) {
	existing := files[path]
	if existing == nil || existing.ID == entry.ID {
		files[path] = entry
		return
	}
	winner := existing
	if entry.isPreferredOver(existing) {
		winner = entry
	}
	winner.HasDuplicate = true
	files[path] = winner
}

func (file *DriveFile) isPreferredOver(other *DriveFile) bool {
	if file.Unsyncable != other.Unsyncable {
		return other.Unsyncable
	}
	if file.IsDirectory != other.IsDirectory {
		return file.IsDirectory
	}
	if !file.IsDirectory && !file.ModifiedTime.Equal(other.ModifiedTime) {
		return file.ModifiedTime.After(other.ModifiedTime)
	}
	return file.ID < other.ID
}

type LocalFile struct {
	Path        string
	ModTime     time.Time
	MD5Checksum string
	IsDirectory bool
	Unsyncable  bool
}

type LocalFileMap map[string]*LocalFile

type FileMetadata struct {
	RemoteMD5Checksum string    `json:"remoteMd5Checksum"`
	LocalMD5Checksum  string    `json:"localMd5Checksum"`
	LocalModTime      time.Time `json:"localModTime"`
	LocalSize         int64     `json:"localSize"`
}

type SyncAction int

const (
	ActionDownloadNew SyncAction = iota
	ActionDownloadUpdate
	ActionUploadNew
	ActionUploadUpdate
	ActionUploadConflict
	ActionDeleteLocal
	ActionDeleteRemote
	ActionCreateLocalFolder
	ActionSkipIdentical
	ActionSkipNoChange
	ActionMoveRemote
	ActionMoveLocal
)

func (s SyncAction) String() string {
	return [...]string{
		"DOWNLOAD_NEW",
		"DOWNLOAD_UPDATE",
		"UPLOAD_NEW",
		"UPLOAD_UPDATE",
		"UPLOAD_CONFLICT",
		"DELETE_LOCAL",
		"DELETE_REMOTE",
		"CREATE_LOCAL_FOLDER",
		"SKIP_IDENTICAL",
		"SKIP_NO_CHANGE",
		"MOVE_REMOTE",
		"MOVE_LOCAL",
	}[s]
}

// SyncTask.FilePath is the old path for moves, and NewPath is the path after the move.
type SyncTask struct {
	Action   SyncAction
	FilePath string
	NewPath  string
}
