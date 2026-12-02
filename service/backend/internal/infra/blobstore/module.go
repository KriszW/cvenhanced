package blobstore

import (
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"go.uber.org/fx"
)

// DefaultPath is used when Storage.Path is not configured (running the API on the host).
// Containers mount a volume and set Storage.Path to /data/blobs.
const DefaultPath = ".data/blobs"

var Module = fx.Provide(func(m *configuration.Manifest) (Store, error) {
	path := m.Storage.Path
	if path == "" {
		path = DefaultPath
	}
	return NewFS(path)
})
