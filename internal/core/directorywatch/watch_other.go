//go:build !windows

package directorywatch

import (
	"context"
	"errors"
	"io"
)

func watch(context.Context, string, func([]string, bool), func(string) bool) (io.Closer, error) {
	return nil, errors.ErrUnsupported
}
