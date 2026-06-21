package main

import (
	"net/http"
	"os"
	"syscall"
	"testing"
	"time"

	"task-manager-api/internal/app"
	"task-manager-api/internal/config"

	"github.com/stretchr/testify/require"
)

func TestRunMissingConfigReturnsError(t *testing.T) {
	if err := run("does-not-exist.yml"); err == nil {
		t.Fatal("expected error for missing config")
	}
}

func TestRunStopsOnSignal(t *testing.T) {
	origNewApp := newAppFromFile
	origNotify := signalNotify
	origSleep := sleep
	defer func() {
		newAppFromFile = origNewApp
		signalNotify = origNotify
		sleep = origSleep
	}()

	cfg := &config.Config{}
	cfg.Server.ShutdownTimeout = time.Second
	stubApp := &app.App{
		Config: cfg,
		HTTP: &http.Server{
			Addr:    "127.0.0.1:0",
			Handler: http.NewServeMux(),
		},
	}

	newAppFromFile = func(string) (*app.App, error) {
		return stubApp, nil
	}
	signalNotify = func(c chan<- os.Signal, sig ...os.Signal) {
		go func() {
			time.Sleep(25 * time.Millisecond)
			c <- syscall.SIGTERM
		}()
	}
	sleep = func(time.Duration) {}

	require.NoError(t, run("ignored.yml"))
}
