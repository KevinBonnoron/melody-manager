//go:build !linux

package ytdlp

import (
	"context"
	"errors"

	"github.com/KevinBonnoron/melody-manager/api/internal/egress"
)

func isolated(context.Context, egress.Control) (launcher, func() error, error) {
	return nil, nil, errors.New("network namespaces are a Linux feature")
}
