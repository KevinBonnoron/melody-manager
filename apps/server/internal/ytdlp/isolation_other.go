//go:build !linux

package ytdlp

import (
	"errors"

	"github.com/KevinBonnoron/melody-manager/api/internal/egress"
)

func isolated(egress.Control) (launcher, error) {
	return nil, errors.New("network namespaces are a Linux feature")
}
