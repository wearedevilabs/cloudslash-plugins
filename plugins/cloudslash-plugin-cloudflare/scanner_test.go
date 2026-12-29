// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

func TestCloudflareScanPaginationFindingsAndReadOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/user/tokens/verify":
			_, _ = w.Write([]byte(`{"success":true,"result":{"status":"active"}}`))
		case r.URL.Path == "/zones" && r.URL.Query().Get("page") == "1":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"z1","name":"active.example","status":"active","paused":false,"plan":{"name":"Free"}}],"result_info":{"page":1,"total_pages":2}}`))
		case r.URL.Path == "/zones" && r.URL.Query().Get("page") == "2":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"z2","name":"pending.example","status":"pending","paused":false,"plan":{"name":"Pro"}}],"result_info":{"page":2,"total_pages":2}}`))
		case r.URL.Path == "/accounts/acc123/workers/scripts":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"edge-fn","modified_on":"2026-10-01T00:00:00Z"}]}`))
		case r.URL.Path == "/accounts/acc123/pages/projects":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"pg1","name":"docs-site","subdomain":"docs.pages.dev"}]}`))
		case r.URL.Path == "/accounts/acc123/r2/buckets":
			_, _ = w.Write([]byte(`{"success":true,"result":{"buckets":[{"name":"backups-r2","location":"WNAM"}]}}`))
		case r.URL.Path == "/accounts/acc123/storage/kv/namespaces":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"kv1","title":"sessions"}]}`))
		case r.URL.Path == "/accounts/acc123/cfd_tunnel":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"tun1","name":"old-office","status":"inactive"}]}`))
		case r.URL.Path == "/accounts/acc123/load_balancers/pools":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10000,"message":"forbidden"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := newCloudflareClient("test-token", srv.URL)
	if err := client.verifyToken(context.Background()); err != nil {
		t.Fatalf("verifyToken: %v", err)
	}

	var batches []*pb.ScanResponse
	if err := scanCloudflare(context.Background(), client, "acc123", func(b *pb.ScanResponse) error {
		batches = append(batches, b)
		return nil
	}); err != nil {
		t.Fatalf("scanCloudflare: %v", err)
	}
	if len(batches) != 1 {
		t.Fatalf("got %d batches, want 1", len(batches))
	}
	b := batches[0]
	if len(b.Nodes) != 7 {
		t.Fatalf("got %d nodes, want 7", len(b.Nodes))
	}
	for _, n := range b.Nodes {
		if _, err := crn.Parse(n.Crn); err != nil {
			t.Fatalf("invalid CRN %q: %v", n.Crn, err)
		}
		if n.Cost != 0 {
			t.Fatalf("expected honest cost=0, got %v for %s", n.Cost, n.Crn)
		}
		var props map[string]any
		if err := json.Unmarshal(n.Properties, &props); err != nil {
			t.Fatal(err)
		}
		if props["cost_known"] != false {
			t.Fatalf("expected cost_known=false for %s", n.Crn)
		}
	}
	if len(b.Findings) != 2 {
		t.Fatalf("got %d findings, want 2 (pending zone + inactive tunnel)", len(b.Findings))
	}

	p := &Provider{}
	if qr, err := p.ApplyQuarantine(context.Background(), &pb.QuarantineRequest{}); err == nil || qr.Success {
		t.Fatalf("ApplyQuarantine must fail closed")
	}
	if rp, err := p.CheckReversibility(context.Background(), &pb.ReversibilityRequest{}); err != nil || rp.Safe {
		t.Fatalf("CheckReversibility must report Safe=false")
	}
}

func TestCloudflareRejectsPaginationCycleAndServerErrors(t *testing.T) {
	cycleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"result":[],"result_info":{"cursor":"same-cursor"}}`))
	}))
	defer cycleSrv.Close()

	err := scanCloudflare(context.Background(), newCloudflareClient("tok", cycleSrv.URL), "", func(*pb.ScanResponse) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cursor cycle error, got %v", err)
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()

	err = scanCloudflare(context.Background(), newCloudflareClient("tok", errSrv.URL), "", func(*pb.ScanResponse) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("expected HTTP 500 error, got %v", err)
	}
}
