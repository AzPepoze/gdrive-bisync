package config

import (
	"regexp"
	"strings"
)

// The settings store regular expressions. People type plain names, where * stands for any text.
const (
	ignoreNameStart = `(^|.*[\\/])`
	ignoreNameEnd   = `([\\/].*|$)`
	anyText         = `[^\\/]*`
)

// IgnorePattern matches a file or folder with this name at any depth.
func IgnorePattern(name string) string {
	parts := strings.Split(name, "*")
	for index, part := range parts {
		parts[index] = regexp.QuoteMeta(part)
	}
	return ignoreNameStart + strings.Join(parts, anyText) + ignoreNameEnd
}

// IgnoreName returns the name that IgnorePattern was given, or a hand-written pattern unchanged.
func IgnoreName(pattern string) string {
	middle, hasStart := strings.CutPrefix(pattern, ignoreNameStart)
	middle, hasEnd := strings.CutSuffix(middle, ignoreNameEnd)
	if !hasStart || !hasEnd {
		return pattern
	}
	name := unquoteMeta(strings.ReplaceAll(middle, anyText, "*"))
	if IgnorePattern(name) != pattern {
		return pattern
	}
	return name
}

func unquoteMeta(text string) string {
	var plain strings.Builder
	escaped := false
	for _, char := range text {
		if char == '\\' && !escaped {
			escaped = true
			continue
		}
		plain.WriteRune(char)
		escaped = false
	}
	return plain.String()
}
