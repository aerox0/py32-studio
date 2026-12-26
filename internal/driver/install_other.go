//go:build !windows

package driver

import "context"

func runElevated(ctx context.Context, file, params, dir string) (uint32, error) {
	return 0, ErrUnsupported
}
