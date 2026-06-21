package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLoadAppliesDefaultsAndValues(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "config.yml")
	content := []byte(`server:
  addr: ":9090"
database:
  dsn: "root:root@tcp(mysql:3306)/task_manager"
redis:
  addr: "redis:6379"
auth:
  jwt_secret: "secret"
email_service:
  base_url: "http://email-mock:8090"
`)
	require.NoError(t, os.WriteFile(path, content, 0o600))

	cfg, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, ":9090", cfg.Server.Addr)
	require.Equal(t, "root:root@tcp(mysql:3306)/task_manager", cfg.Database.DSN)
	require.Equal(t, "redis:6379", cfg.Redis.Addr)
	require.Equal(t, "secret", cfg.Auth.JWTSecret)
	require.Equal(t, "http://email-mock:8090", cfg.EmailService.BaseURL)
	require.Equal(t, 25, cfg.Database.MaxOpenConns)
	require.Equal(t, 25, cfg.Database.MaxIdleConns)
	require.Equal(t, 5*time.Minute, cfg.Database.ConnMaxLifetime)
	require.Equal(t, 24*time.Hour, cfg.Auth.TokenTTL)
	require.Equal(t, 2*time.Second, cfg.EmailService.Timeout)
	require.Equal(t, 10*time.Second, cfg.Server.ReadTimeout)
	require.Equal(t, 10*time.Second, cfg.Server.WriteTimeout)
	require.Equal(t, 15*time.Second, cfg.Server.ShutdownTimeout)
}
