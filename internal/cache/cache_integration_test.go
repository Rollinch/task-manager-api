package cache

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestTaskCacheSetGetInvalidate(t *testing.T) {
	ctx := context.Background()

	redisC, err := tc.GenericContainer(ctx, tc.GenericContainerRequest{
		ContainerRequest: tc.ContainerRequest{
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

	c := NewTaskCache(rdb)
	payload := map[string]any{"items": []map[string]any{{"id": 1}}, "total": 1}
	require.NoError(t, c.Set(ctx, 1, "todo", nil, 1, 20, payload, time.Minute))

	var got map[string]any
	ok, err := c.Get(ctx, 1, "todo", nil, 1, 20, &got)
	require.NoError(t, err)
	require.True(t, ok)
	b, _ := json.Marshal(got)
	require.Contains(t, string(b), "\"total\":1")

	id := uint64(7)
	require.NoError(t, c.Set(ctx, 1, "done", &id, 2, 50, payload, time.Minute))
	require.NoError(t, c.InvalidateTeam(ctx, 1))
	ok, err = c.Get(ctx, 1, "todo", nil, 1, 20, &got)
	require.NoError(t, err)
	require.False(t, ok)
}

func TestTaskCacheMiss(t *testing.T) {
	ctx := context.Background()
	redisC, err := tc.GenericContainer(ctx, tc.GenericContainerRequest{
		ContainerRequest: tc.ContainerRequest{
			Image:        "redis:7.4-alpine",
			ExposedPorts: []string{"6379/tcp"},
			WaitingFor:   wait.ForListeningPort("6379/tcp").WithStartupTimeout(30 * time.Second),
		},
		Started: true,
	})
	require.NoError(t, err)
	defer func() { _ = redisC.Terminate(ctx) }()

	host, _ := redisC.Host(ctx)
	port, _ := redisC.MappedPort(ctx, "6379/tcp")
	rdb := redis.NewClient(&redis.Options{Addr: net.JoinHostPort(host, port.Port())})
	t.Cleanup(func() { _ = rdb.Close() })

	var got map[string]any
	c := NewTaskCache(rdb)
	ok, err := c.Get(ctx, 99, "todo", nil, 1, 20, &got)
	require.NoError(t, err)
	require.False(t, ok)
}
