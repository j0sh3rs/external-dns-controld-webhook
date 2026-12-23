/*
Copyright 2026 j0sh3rs.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/j0sh3rs/external-dns-controld-webhook/internal/controld"
	"github.com/j0sh3rs/external-dns-controld-webhook/internal/provider"
	"github.com/j0sh3rs/external-dns-controld-webhook/internal/server"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

// run serves until ctx is cancelled or a listener fails.
func run(ctx context.Context) error {
	token := os.Getenv("CONTROLD_API_TOKEN")
	if token == "" {
		return errors.New("CONTROLD_API_TOKEN is required")
	}
	apiURL := env("CONTROLD_API_URL", "https://api.controld.com")
	if err := controld.ValidateBaseURL(apiURL); err != nil {
		return err
	}
	client := controld.NewClient(apiURL, token, &http.Client{Timeout: 30 * time.Second})
	p, err := provider.New(client, provider.Config{
		Profiles:        provider.SplitList(os.Getenv("CONTROLD_PROFILES")),
		DefaultProfiles: provider.SplitList(os.Getenv("CONTROLD_DEFAULT_PROFILES")),
		OwnerComment:    env("CONTROLD_OWNER_COMMENT", "managed by external-dns"),
		DomainFilter:    provider.SplitList(os.Getenv("CONTROLD_DOMAIN_FILTER")),
	})
	if err != nil {
		return err
	}

	failed := make(chan error, 2)
	health := &http.Server{Addr: env("HEALTH_LISTEN", ":8080"), Handler: server.HealthHandler(p.Ready), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := health.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()

	webhook := &http.Server{
		Addr:              env("WEBHOOK_LISTEN", "127.0.0.1:8888"),
		Handler:           server.WebhookHandler(p),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
	}
	go func() {
		log.Infof("controld webhook listening on %s", webhook.Addr)
		if err := webhook.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// Drain so an in-flight ApplyChanges can finish its delete-then-create instead of
	// leaving a hostname without a rule; capped below the default 30s pod grace period.
	sctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := webhook.Shutdown(sctx); err != nil {
		log.Errorf("webhook shutdown: %v", err)
	}
	_ = health.Shutdown(sctx)
	return nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
