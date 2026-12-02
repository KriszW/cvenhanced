package hosting

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func publicKeyPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func TestLoginWiring(t *testing.T) {
	tests := []struct {
		name      string
		publicKey string
		sessions  bool
		required  bool
		wantErr   string
		wantLog   bool
	}{
		{name: "login off: no key, no session checker", wantLog: true},
		{name: "login on", publicKey: publicKeyPEM(t), sessions: true},
		{name: "key without session checker fails", publicKey: publicKeyPEM(t), wantErr: "no auth.SessionChecker"},
		{name: "broken key fails", publicKey: "not a pem", sessions: true, wantErr: "not a valid PEM"},
		{name: "required without a key fails", required: true, wantErr: "login is required (hosting.WithLoginRequired) but jwt.publicKey is empty"},
		{name: "required with a key", required: true, publicKey: publicKeyPEM(t), sessions: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.InfoLevel)
			opts := []fx.Option{
				fx.NopLogger,
				fx.Supply(zap.New(core), &configuration.JwtConfig{PublicKey: tt.publicKey, Issuer: "svc", Audience: "svc"}),
				fx.Provide(auth.NewJwtService),
				fx.Invoke(checkLoginWiring),
			}
			if tt.required {
				opts = append(opts, WithLoginRequired())
			}
			if tt.sessions {
				opts = append(opts, fx.Provide(func() auth.SessionChecker { return sessions{} }))
			}
			err := fx.New(opts...).Err()
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("err = %v, want %q", err, tt.wantErr)
			}
			if got := logs.FilterMessage("login not configured: all requests are anonymous").Len() == 1; got != tt.wantLog {
				t.Errorf("startup log line logged = %v", got)
			}
		})
	}
}
