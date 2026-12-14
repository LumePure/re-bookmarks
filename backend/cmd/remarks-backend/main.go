package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/api"
	"github.com/waangzh/re-bookmarks/backend/internal/app"
	"github.com/waangzh/re-bookmarks/backend/internal/classifier"
	"github.com/waangzh/re-bookmarks/backend/internal/config"
	"github.com/waangzh/re-bookmarks/backend/internal/jobs"
	"github.com/waangzh/re-bookmarks/backend/internal/resolver"
	"github.com/waangzh/re-bookmarks/backend/internal/security"
)

func main() {
	if err := run(); err != nil {
		log.Printf("classification backend stopped: %v", err)
		os.Exit(1)
	}
}

func run() error {
	serviceConfig, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	store, err := jobs.NewSQLiteStore(serviceConfig.DatabasePath)
	if err != nil {
		return err
	}
	defer store.Close()

	urlPolicy := security.NewURLPolicy(nil)
	httpClient := security.NewHTTPClient(urlPolicy, serviceConfig.HTTPTimeout)
	evidenceResolver := resolver.New(app.BuildProviders(serviceConfig, httpClient), urlPolicy)
	runner := jobs.NewRunner(store, evidenceResolver)
	var classificationStrategy api.ClassificationStrategy
	if serviceConfig.AIConfigured() {
		aiClient := classifier.NewOpenAICompatibleClient(
			&http.Client{Timeout: serviceConfig.HTTPTimeout},
			serviceConfig.AIEndpoint,
			serviceConfig.AIAPIKey,
			serviceConfig.AIModel,
		)
		classificationStrategy = classifier.NewStrategy(aiClient)
	}
	apiServer := api.NewServer(store, runner, urlPolicy, classificationStrategy, serviceConfig.BackendToken)

	server := &http.Server{
		Addr:              serviceConfig.ListenAddress,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      15 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()

	log.Printf("classification backend listening on %s", serviceConfig.ListenAddress)
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
