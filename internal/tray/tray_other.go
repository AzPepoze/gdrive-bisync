//go:build !windows

package tray

import (
	"context"

	"gdrive-bisync/internal/desktop"
)

func Run(context.Context, Actions) error {
	return desktop.ErrUnsupported
}
