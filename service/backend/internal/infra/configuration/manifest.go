package configuration

type Manifest struct {
	MetaData MetaData
	Data     Persistence
	Secret   Secrets
	Jwt      JwtConfig
	Storage  Storage
}

// Storage configures the blob store (uploaded files).
type Storage struct {
	// Path is the blob directory; empty = blobstore.DefaultPath.
	Path string
}

type MetaData struct {
	Name string
	Port int
}

type Persistence struct {
	ConnectionString string
}

type Secrets struct {
}

type JwtConfig struct {
	PublicKey string

	// SessionCookie is the cookie that carries the JWT for browser clients.
	// Set by the service at startup, not from YAML.
	SessionCookie string `mapstructure:"-"`

	Issuer   string
	Audience string
}
