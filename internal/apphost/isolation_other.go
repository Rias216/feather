//go:build !windows

package apphost

import (
	"context"
	"os"
)

func desktopIsolation(*privateDesktop) *Isolation { return nil }

func desktopFiles(*privateDesktop) *os.Root { return nil }
func desktopDataDir(*privateDesktop) string { return "" }
func isolatedExec(context.Context, *privateDesktop, Request) (any, bool, error) {
	return nil, false, nil
}
