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

// Package server exposes a provider over the ExternalDNS webhook HTTP contract.
package server

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	log "github.com/sirupsen/logrus"
	"sigs.k8s.io/external-dns/provider"
	"sigs.k8s.io/external-dns/provider/webhook/api"
)

// WebhookHandler serves negotiate (/), /records and /adjustendpoints.
func WebhookHandler(p provider.Provider) http.Handler {
	ws := &api.WebhookServer{Provider: p, MaxBodySize: 4 << 20}
	mux := http.NewServeMux()
	mux.HandleFunc("/", ws.NegotiateHandler)
	mux.HandleFunc(api.UrlRecords, ws.RecordsHandler)
	mux.HandleFunc(api.UrlAdjustEndpoints, ws.AdjustEndpointsHandler)
	return mux
}

// readyTTL bounds how often /readyz calls the Control D API; kubelet probes run every few seconds.
const readyTTL = 30 * time.Second

// HealthHandler serves /healthz (liveness), /readyz and /metrics, kept off the
// webhook port so the webhook can stay bound to localhost. /readyz reports
// whether ready succeeds, so a revoked token shows as NotReady instead of
// silent retries; the answer is cached for readyTTL.
func HealthHandler(ready func(context.Context) error) http.Handler {
	var (
		mu   sync.Mutex
		at   time.Time
		last error
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if at.IsZero() || time.Since(at) > readyTTL {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			last = ready(ctx)
			cancel()
			at = time.Now()
			if last != nil {
				log.Warnf("controld: readiness check failed: %v", last)
			}
		}
		err := last
		mu.Unlock()
		if err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle("/metrics", promhttp.Handler())
	return mux
}
