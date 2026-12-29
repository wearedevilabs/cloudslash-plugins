// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

func TestVercelScanCursorPaginationFindingsAndNoPII(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	oldMs := now.Add(-120 * 24 * time.Hour).UnixMilli()
	freshMs := now.Add(-5 * 24 * time.Hour).UnixMilli()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer vc-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/user":
			_, _ = w.Write([]byte(`{"user":{"username":"demo"}}`))
		case "/v9/projects":
			if r.URL.Query().Get("until") == "" {
				_, _ = w.Write([]byte(`{"projects":[{"id":"prj_1","name":"active-app","framework":"nextjs","updatedAt":` + jsonInt(freshMs) + `}],"pagination":{"count":1,"next":1000}}`))
			} else {
				_, _ = w.Write([]byte(`{"projects":[{"id":"prj_2","name":"stale-app","framework":"vite","updatedAt":` + jsonInt(oldMs) + `}],"pagination":{"count":1,"next":null}}`))
			}
		case "/v6/deployments":
			_, _ = w.Write([]byte(`{"deployments":[{"uid":"dpl_1","name":"preview-err","state":"ERROR","created":` + jsonInt(freshMs) + `,"url":"preview.example"},{"uid":"dpl_2","name":"preview-old","state":"READY","created":` + jsonInt(oldMs) + `,"url":"old.example"}],"pagination":{"count":2,"next":null}}`))
		case "/v5/domains":
			_, _ = w.Write([]byte(`{"domains":[{"name":"unverified.example","verified":false},{"name":"ok.example","verified":true}],"pagination":{"count":2,"next":null}}`))
		case "/v2/teams/team_1/members":
			_, _ = w.Write([]byte(`{"members":[{"uid":"u1","email":"secret-member@example.invalid"},{"uid":"u2","email":"other@example.invalid"}],"pagination":{"count":2,"next":null}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := newVercelClient("vc-tok", "team_1", srv.URL)
	if err := client.verifyToken(context.Background()); err != nil {
		t.Fatalf("verifyToken: %v", err)
	}

	var batches []*pb.ScanResponse
	if err := scanVercel(context.Background(), client, "team_1", 90, now, func(b *pb.ScanResponse) error {
		batches = append(batches, b)
		return nil
	}); err != nil {
		t.Fatalf("scanVercel: %v", err)
	}
	b := batches[0]
	if len(b.Nodes) != 7 {
		t.Fatalf("got %d nodes, want 7", len(b.Nodes))
	}
	for _, n := range b.Nodes {
		if _, err := crn.Parse(n.Crn); err != nil {
			t.Fatalf("invalid CRN %q: %v", n.Crn, err)
		}
		if strings.Contains(string(n.Properties), "secret-member@example.invalid") {
			t.Fatalf("member email leaked into properties: %s", n.Properties)
		}
	}
	if len(b.Findings) != 4 {
		t.Fatalf("got %d findings, want 4 (stale project, error deploy, old deploy, unverified domain)", len(b.Findings))
	}

	p := &Provider{}
	if qr, err := p.ApplyQuarantine(context.Background(), &pb.QuarantineRequest{}); err == nil || qr.Success {
		t.Fatalf("ApplyQuarantine must fail closed")
	}
	if rp, err := p.CheckReversibility(context.Background(), &pb.ReversibilityRequest{}); err != nil || rp.Safe {
		t.Fatalf("CheckReversibility must report Safe=false")
	}
}

func TestVercelRejectsCursorCycleAndErrors(t *testing.T) {
	cycleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"projects":[],"pagination":{"count":0,"next":42}}`))
	}))
	defer cycleSrv.Close()

	err := scanVercel(context.Background(), newVercelClient("tok", "", cycleSrv.URL), "", 90, time.Now(), func(*pb.ScanResponse) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cursor cycle error, got %v", err)
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()

	err = scanVercel(context.Background(), newVercelClient("tok", "", errSrv.URL), "", 90, time.Now(), func(*pb.ScanResponse) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("expected HTTP 500 error, got %v", err)
	}
}

func jsonInt(v int64) string {
	return string(appendInt(nil, v))
}

func appendInt(dst []byte, v int64) []byte {
	if v == 0 {
		return append(dst, '0')
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return append(dst, buf[i:]...)
}
