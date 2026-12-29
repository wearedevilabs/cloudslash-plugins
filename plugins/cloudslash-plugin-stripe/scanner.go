// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

const (
	defaultStripeBaseURL = "https://api.stripe.com"
	maxResponseBytes     = 10 << 20
	maxPages             = 200
)

var zeroDecimalCurrencies = map[string]bool{
	"bif": true, "clp": true, "djf": true, "gnf": true, "jpy": true,
	"kmf": true, "krw": true, "mga": true, "pyg": true, "rwf": true,
	"ugx": true, "vnd": true, "vuv": true, "xaf": true, "xof": true, "xpf": true,
}

func minorToMajor(minor int64, currency string) float64 {
	c := strings.ToLower(strings.TrimSpace(currency))
	if zeroDecimalCurrencies[c] {
		return float64(minor)
	}
	return float64(minor) / 100.0
}

type stripeClient struct {
	apiKey  string
	baseURL string
	http    *http.Client
}

func newStripeClient(apiKey, baseURL string) stripeClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultStripeBaseURL
	}
	return stripeClient{
		apiKey:  strings.TrimSpace(apiKey),
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c stripeClient) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	if c.apiKey == "" {
		return nil, errors.New("STRIPE_API_KEY is required (restricted read-only rak_... key)")
	}
	target := c.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("stripe %s request failed: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("stripe %s returned HTTP %d", path, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(data) > maxResponseBytes {
		return nil, fmt.Errorf("stripe %s response unreadable or exceeds 10 MiB", path)
	}
	return data, nil
}

func (c stripeClient) checkBalance(ctx context.Context) error {
	_, err := c.get(ctx, "/v1/balance", nil)
	return err
}

func (c stripeClient) detectAccountID(ctx context.Context) string {
	data, err := c.get(ctx, "/v1/account", nil)
	if err != nil {
		return ""
	}
	var acct struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &acct); err != nil {
		return ""
	}
	return strings.TrimSpace(acct.ID)
}

// stripeBalanceTxn intentionally decodes ONLY non-PII numeric/category fields.
// Customer IDs, emails, cardholder names, PANs, charge IDs, and descriptions
// are never decoded or retained.
type stripeFeeDetail struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Type     string `json:"type"`
}

type stripeBalanceTxn struct {
	ID         string            `json:"id"` // used strictly for pagination cursor, never emitted
	Type       string            `json:"type"`
	Currency   string            `json:"currency"`
	Amount     int64             `json:"amount"`
	Fee        int64             `json:"fee"`
	FeeDetails []stripeFeeDetail `json:"fee_details"`
}

type feeBucketKey struct {
	txnType  string
	currency string
}

type feeBucket struct {
	txnType     string
	currency    string
	count       int
	grossMinor  int64
	feeMinor    int64
	detailMinor map[string]int64
}

func scanStripeFees(ctx context.Context, client stripeClient, accountID string, lookbackDays int, now time.Time, send func(*pb.ScanResponse) error) error {
	if lookbackDays <= 0 {
		lookbackDays = defaultLookbackDays
	}
	account := strings.TrimSpace(accountID)
	if account == "" {
		account = client.detectAccountID(ctx)
	}
	if account == "" {
		account = "stripe-account"
	}

	since := now.Add(-time.Duration(lookbackDays) * 24 * time.Hour).Unix()
	buckets := map[feeBucketKey]*feeBucket{}
	seenCursors := map[string]bool{}
	startingAfter := ""

	for page := 0; page < maxPages; page++ {
		q := url.Values{
			"limit":        {"100"},
			"created[gte]": {strconv.FormatInt(since, 10)},
		}
		if startingAfter != "" {
			q.Set("starting_after", startingAfter)
		}
		data, err := client.get(ctx, "/v1/balance_transactions", q)
		if err != nil {
			return err
		}
		var list struct {
			Data    []stripeBalanceTxn `json:"data"`
			HasMore bool               `json:"has_more"`
		}
		if err := json.Unmarshal(data, &list); err != nil {
			return fmt.Errorf("invalid stripe balance_transactions response: %w", err)
		}

		for _, tx := range list.Data {
			t := strings.ToLower(strings.TrimSpace(tx.Type))
			if t == "" {
				t = "unknown"
			}
			cur := strings.ToLower(strings.TrimSpace(tx.Currency))
			if cur == "" {
				cur = "unknown"
			}
			key := feeBucketKey{txnType: t, currency: cur}
			b, ok := buckets[key]
			if !ok {
				b = &feeBucket{txnType: t, currency: cur, detailMinor: map[string]int64{}}
				buckets[key] = b
			}
			b.count++
			gross := tx.Amount
			if gross < 0 {
				gross = -gross
			}
			b.grossMinor += gross
			b.feeMinor += tx.Fee
			for _, fd := range tx.FeeDetails {
				ft := strings.ToLower(strings.TrimSpace(fd.Type))
				if ft == "" {
					ft = "other"
				}
				b.detailMinor[ft] += fd.Amount
			}
		}

		if !list.HasMore || len(list.Data) == 0 {
			break
		}
		nextCursor := strings.TrimSpace(list.Data[len(list.Data)-1].ID)
		if nextCursor == "" || seenCursors[nextCursor] {
			return errors.New("stripe balance_transactions pagination cycle or missing cursor")
		}
		seenCursors[nextCursor] = true
		startingAfter = nextCursor
	}

	keys := make([]feeBucketKey, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].txnType != keys[j].txnType {
			return keys[i].txnType < keys[j].txnType
		}
		return keys[i].currency < keys[j].currency
	})

	batch := &pb.ScanResponse{}
	monthScale := 30.0 / float64(lookbackDays)

	for _, k := range keys {
		b := buckets[k]
		feeNative := minorToMajor(b.feeMinor, b.currency)
		grossNative := minorToMajor(b.grossMinor, b.currency)
		monthlyNative := math.Round(feeNative*monthScale*100) / 100

		var effectiveRatePct float64
		if grossNative > 0 {
			effectiveRatePct = math.Round((feeNative/grossNative)*10000) / 100
		}

		detailBreakdown := map[string]float64{}
		for ft, amt := range b.detailMinor {
			detailBreakdown[ft] = minorToMajor(amt, b.currency)
		}

		isUSD := b.currency == "usd"
		costUSD := 0.0
		if isUSD && monthlyNative > 0 {
			costUSD = monthlyNative
		}

		resourceID := fmt.Sprintf("%s-%s", b.txnType, b.currency)
		nodeCRN := crn.New(providerName, "global", "fees", "fee-bucket", account, resourceID).String()
		if _, err := crn.Parse(nodeCRN); err != nil {
			return fmt.Errorf("invalid CRN for %s: %w", resourceID, err)
		}
		props := map[string]any{
			"transaction_type":       b.txnType,
			"currency":               b.currency,
			"lookback_days":          lookbackDays,
			"transaction_count":      b.count,
			"gross_volume_native":    grossNative,
			"fee_total_native":       feeNative,
			"fee_monthly_native":     monthlyNative,
			"effective_fee_rate_pct": effectiveRatePct,
			"fee_details_native":     detailBreakdown,
			"cost_monthly":           costUSD,
			"cost_known":             isUSD,
			"pii_policy":             "aggregated metrics only; zero customer PII collected or emitted",
		}
		enc, err := json.Marshal(props)
		if err != nil {
			return err
		}
		batch.Nodes = append(batch.Nodes, &pb.Node{Crn: nodeCRN, Properties: enc, Cost: costUSD})

		if b.txnType == "adjustment" && b.feeMinor > 0 {
			batch.Findings = append(batch.Findings, &pb.Finding{
				Crn:                 nodeCRN,
				IsWaste:             true,
				RiskScore:           80,
				Reason:              fmt.Sprintf("Dispute/adjustment fees of %.2f %s observed over %d days", feeNative, strings.ToUpper(b.currency), lookbackDays),
				SuggestedAction:     "Review dispute evidence workflows and Radar fraud rules",
				ProjectedSavingsUsd: costUSD,
			})
		} else if (b.txnType == "charge" || b.txnType == "payment") && b.grossMinor > 0 && effectiveRatePct > 3.5 {
			batch.Findings = append(batch.Findings, &pb.Finding{
				Crn:                 nodeCRN,
				IsWaste:             true,
				RiskScore:           60,
				Reason:              fmt.Sprintf("Effective processing fee rate %.2f%% (%s) exceeds 3.5%% benchmark", effectiveRatePct, strings.ToUpper(b.currency)),
				SuggestedAction:     "Audit card-mix, international surcharges, and billing add-on fees",
				ProjectedSavingsUsd: 0,
			})
		}
	}

	if len(batch.Nodes) == 0 && len(batch.Findings) == 0 {
		return nil
	}
	return send(batch)
}
