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
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

func TestStripeScanAggregationZeroDecimalNonUSDAndZeroPII(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer rak_test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/balance":
			_, _ = w.Write([]byte(`{"available":[]}`))
		case "/v1/account":
			_, _ = w.Write([]byte(`{"id":"acct_synthetic_001"}`))
		case "/v1/balance_transactions":
			if r.URL.Query().Get("starting_after") == "" {
				// Page 1: USD charge with >3.5% effective fee + synthetic PII fields that MUST be stripped
				_, _ = w.Write([]byte(`{
					"has_more": true,
					"data": [
						{
							"id": "txn_1",
							"type": "charge",
							"currency": "usd",
							"amount": 10000,
							"fee": 420,
							"description": "Invoice for Jane Doe SecretCorp",
							"customer_email": "jane.doe@secret.invalid",
							"source": "ch_secret_999",
							"fee_details": [{"amount": 420, "currency": "usd", "type": "stripe_fee"}]
						}
					]
				}`))
			} else {
				// Page 2: USD dispute adjustment + JPY zero-decimal charge
				_, _ = w.Write([]byte(`{
					"has_more": false,
					"data": [
						{
							"id": "txn_2",
							"type": "adjustment",
							"currency": "usd",
							"amount": -5000,
							"fee": 1500,
							"description": "Dispute from bob@secret.invalid",
							"fee_details": [{"amount": 1500, "currency": "usd", "type": "stripe_fee"}]
						},
						{
							"id": "txn_3",
							"type": "charge",
							"currency": "jpy",
							"amount": 10000,
							"fee": 360,
							"fee_details": [{"amount": 360, "currency": "jpy", "type": "stripe_fee"}]
						}
					]
				}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := newStripeClient("rak_test", srv.URL)
	if err := client.checkBalance(context.Background()); err != nil {
		t.Fatalf("checkBalance: %v", err)
	}

	var batches []*pb.ScanResponse
	if err := scanStripeFees(context.Background(), client, "", 30, now, func(b *pb.ScanResponse) error {
		batches = append(batches, b)
		return nil
	}); err != nil {
		t.Fatalf("scanStripeFees: %v", err)
	}
	b := batches[0]
	if len(b.Nodes) != 3 {
		t.Fatalf("got %d nodes, want 3 (adjustment-usd, charge-jpy, charge-usd)", len(b.Nodes))
	}

	byID := map[string]*pb.Node{}
	for _, n := range b.Nodes {
		parsed, err := crn.Parse(n.Crn)
		if err != nil {
			t.Fatalf("invalid CRN %q: %v", n.Crn, err)
		}
		byID[parsed.ID] = n
		raw := n.Crn + " " + string(n.Properties)
		for _, forbidden := range []string{"jane.doe@secret.invalid", "bob@secret.invalid", "Jane Doe", "SecretCorp", "ch_secret_999", "txn_1", "txn_2", "txn_3"} {
			if strings.Contains(raw, forbidden) {
				t.Fatalf("PII/transaction identifier %q leaked in output: %s", forbidden, raw)
			}
		}
	}

	if byID["adjustment-usd"].Cost != 15.0 {
		t.Fatalf("expected adjustment-usd cost=15.0, got %v", byID["adjustment-usd"].Cost)
	}
	if byID["charge-usd"].Cost != 4.2 {
		t.Fatalf("expected charge-usd cost=4.2, got %v", byID["charge-usd"].Cost)
	}
	if byID["charge-jpy"].Cost != 0 {
		t.Fatalf("expected non-USD charge-jpy cost=0 (no fabricated FX), got %v", byID["charge-jpy"].Cost)
	}
	var jpyProps map[string]any
	if err := json.Unmarshal(byID["charge-jpy"].Properties, &jpyProps); err != nil {
		t.Fatal(err)
	}
	if jpyProps["fee_total_native"] != float64(360) || jpyProps["cost_known"] != false {
		t.Fatalf("unexpected jpy props: %+v", jpyProps)
	}

	if len(b.Findings) != 3 {
		t.Fatalf("got %d findings, want 3 (usd dispute + jpy >3.5%% + usd >3.5%%)", len(b.Findings))
	}
	for _, f := range b.Findings {
		if strings.Contains(f.Reason, "secret") || strings.Contains(f.Reason, "Jane") {
			t.Fatalf("PII leaked in finding reason: %s", f.Reason)
		}
	}

	p := &Provider{}
	if qr, err := p.ApplyQuarantine(context.Background(), &pb.QuarantineRequest{}); err == nil || qr.Success {
		t.Fatalf("ApplyQuarantine must fail closed")
	}
	if rp, err := p.CheckReversibility(context.Background(), &pb.ReversibilityRequest{}); err != nil || rp.Safe {
		t.Fatalf("CheckReversibility must report Safe=false")
	}
}

func TestStripeRejectsPaginationCycleAndErrors(t *testing.T) {
	cycleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"has_more":true,"data":[{"id":"txn_loop","type":"charge","currency":"usd","amount":100,"fee":3}]}`))
	}))
	defer cycleSrv.Close()

	err := scanStripeFees(context.Background(), newStripeClient("rak_test", cycleSrv.URL), "acct_1", 30, time.Now(), func(*pb.ScanResponse) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected pagination cycle error, got %v", err)
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()

	err = scanStripeFees(context.Background(), newStripeClient("rak_test", errSrv.URL), "acct_1", 30, time.Now(), func(*pb.ScanResponse) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("expected HTTP 500 error, got %v", err)
	}
}
