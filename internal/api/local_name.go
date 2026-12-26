package api

import (
	"path/filepath"
	"runtime"
	"strings"
)

const (
	windowsForbiddenCharacters = `<>:"/\|?*`
	firstPrintableCharacter    = ' '
)

// canStoreName reports whether this computer can save a file under a Drive name.
func canStoreName(name string) bool {
	if runtime.GOOS == "windows" {
		return canStoreNameOnWindows(name)
	}
	return !strings.Contains(name, "/")
}

func canStoreNameOnWindows(name string) bool {
	if strings.ContainsAny(name, windowsForbiddenCharacters) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return false
	}
	for _, character := range name {
		if character < firstPrintableCharacter {
			return false
		}
	}
	return filepath.IsLocal(name)
}
