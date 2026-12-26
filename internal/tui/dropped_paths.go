package tui

import (
	"net/url"
	"regexp"
	"strings"
)

// ============================
// Config
// ============================

const (
	fileURLPrefix     = "file:///"
	powerShellCallOp  = "& "
	driveStartPattern = `[A-Za-z]:[\\/]`
)

var (
	drivePrefix           = regexp.MustCompile(driveStartPattern)
	drivePrefixAfterSpace = regexp.MustCompile(`\s` + driveStartPattern)
)

// ============================
// Main logic
// ============================

func DroppedPaths(text string) []string {
	var paths []string
	rest := strings.TrimSpace(text)
	for rest != "" {
		var pieces []string
		pieces, rest = takeDropped(rest)
		for _, piece := range pieces {
			if piece != "" {
				paths = append(paths, decodeFileURL(piece))
			}
		}
		rest = strings.TrimSpace(rest)
	}
	return paths
}

func takeDropped(text string) ([]string, string) {
	text = strings.TrimPrefix(text, powerShellCallOp)
	if text == "" {
		return nil, ""
	}
	if quote := text[0]; quote == '"' || quote == '\'' {
		return takeQuoted(text, quote)
	}
	end := strings.IndexAny(text, `"'`)
	if end < 0 {
		return splitUnquoted(text), ""
	}
	return splitUnquoted(text[:end]), text[end:]
}

func takeQuoted(text string, quote byte) ([]string, string) {
	end := strings.IndexByte(text[1:], quote)
	if end < 0 {
		return []string{text[1:]}, ""
	}
	return []string{text[1 : end+1]}, strings.TrimSpace(text[end+2:])
}

func splitUnquoted(chunk string) []string {
	chunk = strings.TrimSpace(chunk)
	if chunk == "" {
		return nil
	}
	if strings.HasPrefix(chunk, "/") || len(drivePrefix.FindAllStringIndex(chunk, -1)) <= 1 {
		return []string{chunk}
	}
	var pieces []string
	start := 0
	for _, location := range drivePrefixAfterSpace.FindAllStringIndex(chunk, -1) {
		pieces = append(pieces, strings.TrimSpace(chunk[start:location[0]]))
		start = location[0]
	}
	return append(pieces, strings.TrimSpace(chunk[start:]))
}

func decodeFileURL(path string) string {
	if !strings.HasPrefix(path, fileURLPrefix) {
		return path
	}
	decoded, err := url.PathUnescape(strings.TrimPrefix(path, fileURLPrefix))
	if err != nil {
		return path
	}
	return decoded
}
