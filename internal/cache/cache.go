package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

type TaskCache struct {
	rdb *redis.Client
}

func NewTaskCache(rdb *redis.Client) *TaskCache { return &TaskCache{rdb: rdb} }

func taskKey(teamID uint64, status string, assigneeID *uint64, page, pageSize int) string {
	if assigneeID == nil {
		return fmt.Sprintf("tasks:%d:%s:nil:%d:%d", teamID, status, page, pageSize)
	}
	return fmt.Sprintf("tasks:%d:%s:%d:%d:%d", teamID, status, *assigneeID, page, pageSize)
}

func (c *TaskCache) Get(ctx context.Context, teamID uint64, status string, assigneeID *uint64, page, pageSize int, dst any) (bool, error) {
	val, err := c.rdb.Get(ctx, taskKey(teamID, status, assigneeID, page, pageSize)).Result()
	if err == redis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(val), dst)
}

func (c *TaskCache) Set(ctx context.Context, teamID uint64, status string, assigneeID *uint64, page, pageSize int, value any, ttl time.Duration) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return c.rdb.Set(ctx, taskKey(teamID, status, assigneeID, page, pageSize), string(b), ttl).Err()
}

func (c *TaskCache) InvalidateTeam(ctx context.Context, teamID uint64) error {
	patterns := []string{
		fmt.Sprintf("tasks:%d:*", teamID),
	}
	for _, p := range patterns {
		iter := c.rdb.Scan(ctx, 0, p, 100).Iterator()
		for iter.Next(ctx) {
			if err := c.rdb.Del(ctx, iter.Val()).Err(); err != nil {
				return err
			}
		}
		if err := iter.Err(); err != nil {
			return err
		}
	}
	return nil
}

func Itoa(v int) string { return strconv.Itoa(v) }
