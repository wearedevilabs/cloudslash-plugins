// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

const (
	defaultCFBaseURL = "https://api.cloudflare.com/client/v4"
	maxResponseBytes = 10 << 20
	maxPages         = 200
)

type errForbidden struct{ path string }

func (e errForbidden) Error() string {
	return fmt.Sprintf("cloudflare %s returned HTTP 403 (missing scope or entitlement)", e.path)
}

type cloudflareClient struct {
	token   string
	baseURL string
	http    *http.Client
}

func newCloudflareClient(token, baseURL string) cloudflareClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultCFBaseURL
	}
	return cloudflareClient{
		token:   strings.TrimSpace(token),
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

type cfAPIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cfResultInfo struct {
	Page       int    `json:"page"`
	PerPage    int    `json:"per_page"`
	Count      int    `json:"count"`
	TotalCount int    `json:"total_count"`
	TotalPages int    `json:"total_pages"`
	Cursor     string `json:"cursor"`
}

type cfEnvelope struct {
	Success    bool            `json:"success"`
	Errors     []cfAPIError    `json:"errors"`
	Result     json.RawMessage `json:"result"`
	ResultInfo *cfResultInfo   `json:"result_info"`
}

func (c cloudflareClient) get(ctx context.Context, path string) (cfEnvelope, error) {
	if c.token == "" {
		return cfEnvelope{}, errors.New("CLOUDFLARE_API_TOKEN is required (read-only Zone/Account scopes)")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return cfEnvelope{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return cfEnvelope{}, fmt.Errorf("cloudflare %s request failed: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden {
		return cfEnvelope{}, errForbidden{path: path}
	}
	if resp.StatusCode != http.StatusOK {
		return cfEnvelope{}, fmt.Errorf("cloudflare %s returned HTTP %d", path, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(data) > maxResponseBytes {
		return cfEnvelope{}, fmt.Errorf("cloudflare %s response unreadable or exceeds 10 MiB", path)
	}
	var env cfEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return cfEnvelope{}, fmt.Errorf("cloudflare %s returned invalid JSON: %w", path, err)
	}
	if !env.Success {
		msg := "request rejected"
		if len(env.Errors) > 0 && env.Errors[0].Message != "" {
			msg = env.Errors[0].Message
		}
		return cfEnvelope{}, fmt.Errorf("cloudflare %s error: %s", path, msg)
	}
	return env, nil
}

func (c cloudflareClient) verifyToken(ctx context.Context) error {
	env, err := c.get(ctx, "/user/tokens/verify")
	if err != nil {
		return err
	}
	var res struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(env.Result, &res); err != nil {
		return fmt.Errorf("invalid token verify response: %w", err)
	}
	if res.Status != "" && !strings.EqualFold(res.Status, "active") {
		return fmt.Errorf("cloudflare API token status is %q (expected active)", res.Status)
	}
	return nil
}

func (c cloudflareClient) listPaged(ctx context.Context, path string) ([]json.RawMessage, error) {
	var out []json.RawMessage
	seenCursors := map[string]bool{}
	seenPages := map[int]bool{}
	cursor := ""

	for page := 1; page <= maxPages; page++ {
		if seenPages[page] {
			return nil, fmt.Errorf("cloudflare %s pagination cycle on page %d", path, page)
		}
		seenPages[page] = true

		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		target := path + sep + "per_page=50&page=" + strconv.Itoa(page)
		if cursor != "" {
			target = path + sep + "per_page=50&cursor=" + url.QueryEscape(cursor)
		}
		env, err := c.get(ctx, target)
		if err != nil {
			return nil, err
		}
		var batch []json.RawMessage
		if len(env.Result) > 0 && string(env.Result) != "null" {
			if err := json.Unmarshal(env.Result, &batch); err != nil {
				return nil, fmt.Errorf("cloudflare %s expected array result: %w", path, err)
			}
		}
		out = append(out, batch...)
		if env.ResultInfo == nil {
			break
		}
		if env.ResultInfo.Cursor != "" {
			if seenCursors[env.ResultInfo.Cursor] {
				return nil, fmt.Errorf("cloudflare %s pagination cursor cycle detected", path)
			}
			seenCursors[env.ResultInfo.Cursor] = true
			cursor = env.ResultInfo.Cursor
			continue
		}
		if env.ResultInfo.TotalPages > 0 {
			if page >= env.ResultInfo.TotalPages {
				break
			}
			if env.ResultInfo.Page != 0 && env.ResultInfo.Page != page {
				return nil, fmt.Errorf("cloudflare %s pagination mismatch: got page %d want %d", path, env.ResultInfo.Page, page)
			}
			continue
		}
		break
	}
	return out, nil
}

func appendNode(batch *pb.ScanResponse, seen map[string]bool, service, kind, account, id string, props map[string]any) (string, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", false, nil
	}
	nodeCRN := crn.New(providerName, "global", service, kind, account, id).String()
	if _, err := crn.Parse(nodeCRN); err != nil {
		return "", false, fmt.Errorf("invalid CRN for %s/%s: %w", kind, id, err)
	}
	if seen[nodeCRN] {
		return nodeCRN, false, nil
	}
	seen[nodeCRN] = true
	if props == nil {
		props = map[string]any{}
	}
	props["cost_monthly"] = 0
	props["cost_known"] = false
	enc, err := json.Marshal(props)
	if err != nil {
		return "", false, err
	}
	batch.Nodes = append(batch.Nodes, &pb.Node{Crn: nodeCRN, Properties: enc, Cost: 0})
	return nodeCRN, true, nil
}

func scanCloudflare(ctx context.Context, client cloudflareClient, accountID string, send func(*pb.ScanResponse) error) error {
	account := strings.TrimSpace(accountID)
	if account == "" {
		account = "default"
	}
	seen := map[string]bool{}
	batch := &pb.ScanResponse{}

	// 1. Zones
	zoneItems, err := client.listPaged(ctx, "/zones")
	if err != nil {
		return err
	}
	for _, raw := range zoneItems {
		var z struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Status string `json:"status"`
			Paused bool   `json:"paused"`
			Plan   struct {
				Name string `json:"name"`
			} `json:"plan"`
		}
		if err := json.Unmarshal(raw, &z); err != nil {
			return fmt.Errorf("invalid cloudflare zone record: %w", err)
		}
		status := strings.ToLower(strings.TrimSpace(z.Status))
		props := map[string]any{
			"name":   z.Name,
			"status": status,
			"paused": z.Paused,
			"plan":   z.Plan.Name,
		}
		nodeCRN, added, err := appendNode(batch, seen, "dns", "zone", account, z.ID, props)
		if err != nil {
			return err
		}
		if added && (status == "pending" || z.Paused) {
			reason := fmt.Sprintf("Cloudflare zone %q is in status %q", z.Name, status)
			if z.Paused {
				reason = fmt.Sprintf("Cloudflare zone %q is paused", z.Name)
			}
			batch.Findings = append(batch.Findings, &pb.Finding{
				Crn:                 nodeCRN,
				IsWaste:             true,
				RiskScore:           45,
				Reason:              reason,
				SuggestedAction:     "Complete DNS activation or remove unused zone",
				ProjectedSavingsUsd: 0,
			})
		}
	}

	// Account-scoped resources require an explicit account ID.
	if strings.TrimSpace(accountID) != "" {
		escAcc := url.PathEscape(accountID)

		// 2. Workers scripts
		if env, err := client.get(ctx, "/accounts/"+escAcc+"/workers/scripts"); err == nil {
			var scripts []struct {
				ID         string `json:"id"`
				ETag       string `json:"etag"`
				ModifiedOn string `json:"modified_on"`
			}
			if err := json.Unmarshal(env.Result, &scripts); err != nil {
				return fmt.Errorf("invalid cloudflare workers list: %w", err)
			}
			for _, s := range scripts {
				if _, _, err := appendNode(batch, seen, "workers", "worker-script", account, s.ID, map[string]any{
					"name":        s.ID,
					"modified_on": s.ModifiedOn,
				}); err != nil {
					return err
				}
			}
		} else if !errors.As(err, &errForbidden{}) {
			return err
		}

		// 3. Pages projects
		if pagesItems, err := client.listPaged(ctx, "/accounts/"+escAcc+"/pages/projects"); err == nil {
			for _, raw := range pagesItems {
				var p struct {
					ID        string `json:"id"`
					Name      string `json:"name"`
					Subdomain string `json:"subdomain"`
					CreatedOn string `json:"created_on"`
				}
				if err := json.Unmarshal(raw, &p); err != nil {
					return fmt.Errorf("invalid cloudflare pages record: %w", err)
				}
				id := p.ID
				if id == "" {
					id = p.Name
				}
				if _, _, err := appendNode(batch, seen, "pages", "pages-project", account, id, map[string]any{
					"name":       p.Name,
					"subdomain":  p.Subdomain,
					"created_on": p.CreatedOn,
				}); err != nil {
					return err
				}
			}
		} else if !errors.As(err, &errForbidden{}) {
			return err
		}

		// 4. R2 buckets
		if env, err := client.get(ctx, "/accounts/"+escAcc+"/r2/buckets"); err == nil {
			var r2 struct {
				Buckets []struct {
					Name         string `json:"name"`
					CreationDate string `json:"creation_date"`
					Location     string `json:"location"`
				} `json:"buckets"`
			}
			if err := json.Unmarshal(env.Result, &r2); err != nil {
				return fmt.Errorf("invalid cloudflare r2 list: %w", err)
			}
			for _, b := range r2.Buckets {
				if _, _, err := appendNode(batch, seen, "r2", "bucket", account, b.Name, map[string]any{
					"name":          b.Name,
					"creation_date": b.CreationDate,
					"location":      b.Location,
				}); err != nil {
					return err
				}
			}
		} else if !errors.As(err, &errForbidden{}) {
			return err
		}

		// 5. KV namespaces
		if kvItems, err := client.listPaged(ctx, "/accounts/"+escAcc+"/storage/kv/namespaces"); err == nil {
			for _, raw := range kvItems {
				var ns struct {
					ID    string `json:"id"`
					Title string `json:"title"`
				}
				if err := json.Unmarshal(raw, &ns); err != nil {
					return fmt.Errorf("invalid cloudflare kv record: %w", err)
				}
				if _, _, err := appendNode(batch, seen, "kv", "kv-namespace", account, ns.ID, map[string]any{
					"title": ns.Title,
				}); err != nil {
					return err
				}
			}
		} else if !errors.As(err, &errForbidden{}) {
			return err
		}

		// 6. Cloudflare Tunnels
		if tunnelItems, err := client.listPaged(ctx, "/accounts/"+escAcc+"/cfd_tunnel?is_deleted=false"); err == nil {
			for _, raw := range tunnelItems {
				var t struct {
					ID     string `json:"id"`
					Name   string `json:"name"`
					Status string `json:"status"`
				}
				if err := json.Unmarshal(raw, &t); err != nil {
					return fmt.Errorf("invalid cloudflare tunnel record: %w", err)
				}
				status := strings.ToLower(strings.TrimSpace(t.Status))
				nodeCRN, added, err := appendNode(batch, seen, "tunnel", "tunnel", account, t.ID, map[string]any{
					"name":   t.Name,
					"status": status,
				})
				if err != nil {
					return err
				}
				if added && (status == "inactive" || status == "down") {
					batch.Findings = append(batch.Findings, &pb.Finding{
						Crn:                 nodeCRN,
						IsWaste:             true,
						RiskScore:           55,
						Reason:              fmt.Sprintf("Cloudflare tunnel %q is %s", t.Name, status),
						SuggestedAction:     "Verify connector health or delete unused tunnel",
						ProjectedSavingsUsd: 0,
					})
				}
			}
		} else if !errors.As(err, &errForbidden{}) {
			return err
		}

		// 7. Load Balancer pools (optional entitlement)
		if lbItems, err := client.listPaged(ctx, "/accounts/"+escAcc+"/load_balancers/pools"); err == nil {
			for _, raw := range lbItems {
				var pool struct {
					ID      string `json:"id"`
					Name    string `json:"name"`
					Enabled bool   `json:"enabled"`
					Healthy bool   `json:"healthy"`
				}
				if err := json.Unmarshal(raw, &pool); err != nil {
					return fmt.Errorf("invalid cloudflare load balancer pool: %w", err)
				}
				if _, _, err := appendNode(batch, seen, "load-balancing", "lb-pool", account, pool.ID, map[string]any{
					"name":    pool.Name,
					"enabled": pool.Enabled,
					"healthy": pool.Healthy,
				}); err != nil {
					return err
				}
			}
		} else if !errors.As(err, &errForbidden{}) {
			return err
		}
	}

	if len(batch.Nodes) == 0 && len(batch.Findings) == 0 {
		return nil
	}
	return send(batch)
}
