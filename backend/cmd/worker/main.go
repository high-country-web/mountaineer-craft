package main

import (
	"backend/internal/worker"
	"context"
	"errors"
	"github.com/joho/godotenv"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	_ = godotenv.Load()
	c, err := worker.LoadConfig()
	if err != nil {
		log.Fatal(err)
	}
	lock, err := worker.LockDirectory(filepath.Dir(c.Directory))
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close()
	b, err := worker.NewBackup(c)
	if err != nil {
		log.Fatalf("Cannot initialize backup worker: %v", err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	s := worker.NewStorageScanner(ctx, c)
	port := os.Getenv("PORT")
	if port == "" {
		port = "4010"
	}
	server := &http.Server{Addr: ":" + strings.TrimPrefix(port, ":"), Handler: worker.Handler(c.ControlToken, b, s), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan struct{})
	go func() { defer close(done); b.Run(ctx) }()
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdown, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		server.Shutdown(shutdown)
	}()
	log.Printf("Go worker listening on %s; backups enabled=%t storage configured=%t", server.Addr, c.Enabled, s.Configured())
	if err = server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
		cancel()
	}
	<-done
	s.Wait()
	<-shutdownDone
	log.Print("Go worker stopped after recovery and state persistence")
}
