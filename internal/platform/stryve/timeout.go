package stryve

import (
	"context"
	"errors"
	"net"
)

func isTimeout(err error) bool {
	var failure net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &failure) && failure.Timeout())
}
