package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"task-manager-api/internal/app"
)

var (
	newAppFromFile = app.NewFromFile
	signalNotify   = signal.Notify
	sleep          = time.Sleep
)

func run(cfgPath string) error {
	a, err := newAppFromFile(cfgPath)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- a.Run(ctx)
	}()

	stop := make(chan os.Signal, 1)
	signalNotify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)

	select {
	case sig := <-stop:
		log.Printf("received signal: %s", sig)
	case err := <-errCh:
		if err != nil {
			log.Printf("server stopped with error: %v", err)
		}
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), a.Config.Server.ShutdownTimeout)
	defer shutdownCancel()

	if err := a.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown error: %v", err)
	}
	sleep(100 * time.Millisecond)
	return nil
}

func main() {
	cfgPath := os.Getenv("APP_CONFIG")
	if cfgPath == "" {
		cfgPath = "config/config.example.yml"
	}

	if err := run(cfgPath); err != nil {
		log.Fatalf("init app: %v", err)
	}
}
