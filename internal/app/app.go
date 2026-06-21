package app

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"

	"task-manager-api/internal/auth"
	"task-manager-api/internal/cache"
	"task-manager-api/internal/config"
	"task-manager-api/internal/db"
	"task-manager-api/internal/email"
	"task-manager-api/internal/service"
	"task-manager-api/internal/store"
	"task-manager-api/internal/web"

	"github.com/redis/go-redis/v9"
)

type App struct {
	Config *config.Config
	DB     *sql.DB
	Redis  *redis.Client
	HTTP   *http.Server
	API    *web.API
}

func NewFromFile(path string) (*App, error) {
	cfg, err := config.Load(path)
	if err != nil {
		return nil, err
	}

	database, err := db.Open(cfg.Database.DSN, cfg.Database.MaxOpenConns, cfg.Database.MaxIdleConns, cfg.Database.ConnMaxLifetime)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	ctx := context.Background()
	migrationsDir := os.Getenv("APP_MIGRATIONS_DIR")
	if migrationsDir == "" {
		migrationsDir = "/migrations"
	}
	if err := db.ApplyMigrations(ctx, database, migrationsDir); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("apply migrations: %w", err)
	}

	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.Addr,
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	})
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = database.Close()
		_ = rdb.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}

	authSvc := auth.New(cfg.Auth.JWTSecret, cfg.Auth.TokenTTL)
	st := store.New(database)
	cch := cache.NewTaskCache(rdb)
	emailClient := email.New(cfg.EmailService.BaseURL, cfg.EmailService.Timeout)
	svc := service.New(st, cch, authSvc, emailClient)
	api := web.New(svc, authSvc)

	srv := &http.Server{
		Addr:         cfg.Server.Addr,
		Handler:      api.Router(),
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}

	return &App{
		Config: cfg,
		DB:     database,
		Redis:  rdb,
		HTTP:   srv,
		API:    api,
	}, nil
}

func (a *App) Run(ctx context.Context) error {
	return a.HTTP.ListenAndServe()
}

func (a *App) Shutdown(ctx context.Context) error {
	if a.HTTP != nil {
		_ = a.HTTP.Shutdown(ctx)
	}
	if a.DB != nil {
		_ = a.DB.Close()
	}
	if a.Redis != nil {
		_ = a.Redis.Close()
	}
	return nil
}
