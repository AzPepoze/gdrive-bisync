package update

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// ============================
// Config
// ============================

// Version is set at build time with -ldflags "-X gdrive-bisync/internal/update.Version=...".
var Version = ""

const (
	CheckInterval    = 6 * time.Hour
	GracePeriod      = 24 * time.Hour
	requestTimeout   = 10 * time.Second
	latestReleaseURL = "https://api.github.com/repos/AzPepoze/gdrive-bisync/releases/latest"
	ReleasePageURL   = "https://github.com/AzPepoze/gdrive-bisync/releases/latest"
	RestartExitCode  = 75
)

const (
	versionPartCount    = 3
	messageTimeLayout   = "2006-01-02 15:04"
	availableMessageFmt = "Version %s is available. Syncing stops on %s until you update: %s"
	requiredMessageFmt  = "Version %s is required. Syncing is stopped until you update: %s"
	systemdPIDVariable  = "SYSTEMD_EXEC_PID"
)

// ============================
// Types
// ============================

type State struct {
	Latest      string    `json:"latest"`
	PublishedAt time.Time `json:"publishedAt"`
	CheckedAt   time.Time `json:"checkedAt"`
}

// ============================
// State
// ============================

func (state State) Outdated(current string) bool {
	currentVersion, currentOK := parseVersion(current)
	latestVersion, latestOK := parseVersion(state.Latest)
	if !currentOK || !latestOK {
		return false
	}
	return lessVersion(currentVersion, latestVersion)
}

func (state State) BlockAt() time.Time {
	return state.PublishedAt.Add(GracePeriod)
}

func (state State) Blocked(current string, now time.Time) bool {
	return state.Outdated(current) && !now.Before(state.BlockAt())
}

// ============================
// Helpers
// ============================

// parseVersion reads "major.minor.patch". Text after the patch number is ignored,
// so git describe output such as "0.1.6.r33.g84b3c77" reads as 0.1.6.
func parseVersion(raw string) ([3]int, bool) {
	var parsed [3]int
	parts := strings.Split(strings.TrimPrefix(raw, "v"), ".")
	if len(parts) < versionPartCount {
		return parsed, false
	}
	for index := range versionPartCount {
		number, ok := parseVersionNumber(parts[index], index == versionPartCount-1)
		if !ok {
			return [3]int{}, false
		}
		parsed[index] = number
	}
	return parsed, true
}

func parseVersionNumber(part string, isPatch bool) (int, bool) {
	digits := leadingDigits(part)
	if digits == "" || (!isPatch && digits != part) {
		return 0, false
	}
	number, err := strconv.Atoi(digits)
	return number, err == nil
}

func leadingDigits(text string) string {
	end := 0
	for end < len(text) && text[end] >= '0' && text[end] <= '9' {
		end++
	}
	return text[:end]
}

// Newer reports whether version is a later release than other. Versions it cannot read are never newer.
func Newer(version, other string) bool {
	left, leftOK := parseVersion(other)
	right, rightOK := parseVersion(version)
	return leftOK && rightOK && lessVersion(left, right)
}

func lessVersion(left [3]int, right [3]int) bool {
	for index := range versionPartCount {
		if left[index] != right[index] {
			return left[index] < right[index]
		}
	}
	return false
}

func Message(state State, blocked bool) string {
	latest := strings.TrimPrefix(state.Latest, "v")
	if blocked {
		return fmt.Sprintf(requiredMessageFmt, latest, ReleasePageURL)
	}
	blockTime := state.BlockAt().Local().Format(messageTimeLayout)
	return fmt.Sprintf(availableMessageFmt, latest, blockTime, ReleasePageURL)
}

// RunBySystemd reports whether this process was started by systemd, which sets SYSTEMD_EXEC_PID to its own PID.
func RunBySystemd() bool {
	return os.Getenv(systemdPIDVariable) == strconv.Itoa(os.Getpid())
}
