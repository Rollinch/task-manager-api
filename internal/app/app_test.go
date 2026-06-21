package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mysql"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestNewFromFileSuccessAndErrors(t *testing.T) {
	t.Run("missing config path", func(t *testing.T) {
		_, err := NewFromFile("does-not-exist.yml")
		require.Error(t, err)
	})

	t.Run("invalid yaml", func(t *testing.T) {
		f, err := os.CreateTemp(t.TempDir(), "cfg-*.yml")
		require.NoError(t, err)
		_, _ = f.WriteString("server: [")
		_ = f.Close()
		_, err = NewFromFile(f.Name())
		require.Error(t, err)
	})

	t.Run("success", func(t *testing.T) {
		ctx := context.Background()

		mysqlC, err := mysql.Run(ctx, "mysql:8.0.36",
			mysql.WithDatabase("task_manager"),
			mysql.WithUsername("root"),
			mysql.WithPassword("root"),
		)
		require.NoError(t, err)
		defer func() { _ = testcontainers.TerminateContainer(mysqlC) }()

		dsn, err := mysqlC.ConnectionString(ctx, "parseTime=true&charset=utf8mb4&loc=Local&multiStatements=true")
		require.NoError(t, err)

		redisC, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
			ContainerRequest: testcontainers.ContainerRequest{
				Image:        "redis:7.4-alpine",
				ExposedPorts: []string{"6379/tcp"},
				WaitingFor:   wait.ForListeningPort("6379/tcp").WithStartupTimeout(30 * time.Second),
			},
			Started: true,
		})
		require.NoError(t, err)
		defer func() { _ = redisC.Terminate(ctx) }()

		host, err := redisC.Host(ctx)
		require.NoError(t, err)
		port, err := redisC.MappedPort(ctx, "6379/tcp")
		require.NoError(t, err)
		rdb := redis.NewClient(&redis.Options{Addr: net.JoinHostPort(host, port.Port())})
		t.Cleanup(func() { _ = rdb.Close() })
		require.Eventually(t, func() bool { return rdb.Ping(ctx).Err() == nil }, 20*time.Second, 200*time.Millisecond)

		cfgFile, err := os.CreateTemp(t.TempDir(), "cfg-*.yml")
		require.NoError(t, err)
		cfg := fmt.Sprintf(`server:
  addr: ":0"
  read_timeout: 5s
  write_timeout: 5s
  shutdown_timeout: 1s

database:
  dsn: %q
  max_open_conns: 4
  max_idle_conns: 2
  conn_max_lifetime: 1m

redis:
  addr: %q
  password: ""
  db: 0

auth:
  jwt_secret: "secret"
  token_ttl: 1h

email_service:
  base_url: "http://127.0.0.1:9"
  timeout: 1s
`, dsn, net.JoinHostPort(host, port.Port()))
		_, err = cfgFile.WriteString(cfg)
		require.NoError(t, err)
		require.NoError(t, cfgFile.Close())

		t.Setenv("APP_MIGRATIONS_DIR", filepath.Join("..", "..", "migrations"))
		app, err := NewFromFile(cfgFile.Name())
		require.NoError(t, err)
		require.NotNil(t, app)
		require.NotNil(t, app.Config)
		require.NotNil(t, app.HTTP)
		require.NotNil(t, app.API)
		require.NoError(t, app.Shutdown(context.Background()))
	})
}

func TestShutdownHandlesNilResources(t *testing.T) {
	a := &App{}
	require.NoError(t, a.Shutdown(context.Background()))
}

func TestRunAndShutdownServer(t *testing.T) {
	srv := &http.Server{
		Addr:    "127.0.0.1:0",
		Handler: http.NewServeMux(),
	}
	a := &App{HTTP: srv, DB: nil, Redis: redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})}

	errCh := make(chan error, 1)
	go func() { errCh <- a.Run(context.Background()) }()

	time.Sleep(150 * time.Millisecond)
	require.NoError(t, a.Shutdown(context.Background()))

	select {
	case err := <-errCh:
		require.Error(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("server did not stop")
	}
}
