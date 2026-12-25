//go:build !windows

package app

import "context"

func pocketCloudRead(context.Context, string, string, func(func(int) string) error) error {
	return errPocketLocalCloud
}
