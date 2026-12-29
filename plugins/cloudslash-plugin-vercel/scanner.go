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
	defaultVercelBaseURL = "https://api.vercel.com"
	maxResponseBytes     = 10 << 20
	maxPages             = 200
)

type vercelClient struct {
	token   string
	teamID  string
	baseURL string
	http    *http.Client
}

func newVercelClient(token, teamID, baseURL string) vercelClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultVercelBaseURL
	}
	return vercelClient{
		token:   strings.TrimSpace(token),
		teamID:  strings.TrimSpace(teamID),
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c vercelClient) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	if c.token == "" {
		return nil, errors.New("VERCEL_TOKEN is required (read-only access token)")
	}
	q := url.Values{}
	for k, vals := range query {
		q[k] = append([]string(nil), vals...)
	}
	if c.teamID != "" && q.Get("teamId") == "" {
		q.Set("teamId", c.teamID)
	}
	target := c.baseURL + path
	if encoded := q.Encode(); encoded != "" {
		target += "?" + encoded
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("vercel %s request failed: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("vercel %s returned HTTP %d", path, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(data) > maxResponseBytes {
		return nil, fmt.Errorf("vercel %s response unreadable or exceeds 10 MiB", path)
	}
	return data, nil
}

func (c vercelClient) verifyToken(ctx context.Context) error {
	_, err := c.get(ctx, "/v2/user", nil)
	return err
}

type vercelPagination struct {
	Count int    `json:"count"`
	Next  *int64 `json:"next"`
}

func (c vercelClient) listCursor(ctx context.Context, path, field string, baseQuery url.Values) ([]json.RawMessage, error) {
	var out []json.RawMessage
	seenCursors := map[int64]bool{}
	var next *int64

	for page := 0; page < maxPages; page++ {
		q := url.Values{}
		for k, vals := range baseQuery {
			q[k] = append([]string(nil), vals...)
		}
		if next != nil {
			q.Set("until", strconv.FormatInt(*next, 10))
		}
		data, err := c.get(ctx, path, q)
		if err != nil {
			return nil, err
		}
		var env map[string]json.RawMessage
		if err := json.Unmarshal(data, &env); err != nil {
			return nil, fmt.Errorf("vercel %s invalid JSON: %w", path, err)
		}
		if rawItems, ok := env[field]; ok && string(rawItems) != "null" {
			var batch []json.RawMessage
			if err := json.Unmarshal(rawItems, &batch); err != nil {
				return nil, fmt.Errorf("vercel %s invalid %s list: %w", path, field, err)
			}
			out = append(out, batch...)
		}
		rawPag, ok := env["pagination"]
		if !ok || len(rawPag) == 0 || string(rawPag) == "null" {
			break
		}
		var pag vercelPagination
		if err := json.Unmarshal(rawPag, &pag); err != nil {
			return nil, fmt.Errorf("vercel %s invalid pagination: %w", path, err)
		}
		if pag.Next == nil || *pag.Next == 0 {
			break
		}
		if seenCursors[*pag.Next] {
			return nil, fmt.Errorf("vercel %s pagination cycle detected at cursor %d", path, *pag.Next)
		}
		seenCursors[*pag.Next] = true
		v := *pag.Next
		next = &v
	}
	return out, nil
}

func appendVercelNode(batch *pb.ScanResponse, seen map[string]bool, service, kind, account, id string, props map[string]any) (string, bool, error) {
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

func scanVercel(ctx context.Context, client vercelClient, teamID string, staleDays int, now time.Time, send func(*pb.ScanResponse) error) error {
	if staleDays <= 0 {
		staleDays = defaultStaleDays
	}
	account := strings.TrimSpace(teamID)
	if account == "" {
		account = "personal"
	}
	staleCutoff := now.Add(-time.Duration(staleDays) * 24 * time.Hour)
	seen := map[string]bool{}
	batch := &pb.ScanResponse{}

	// 1. Projects
	projects, err := client.listCursor(ctx, "/v9/projects", "projects", url.Values{"limit": {"100"}})
	if err != nil {
		return err
	}
	for _, raw := range projects {
		var p struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Framework string `json:"framework"`
			UpdatedAt int64  `json:"updatedAt"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return fmt.Errorf("invalid vercel project: %w", err)
		}
		id := p.ID
		if id == "" {
			id = p.Name
		}
		var updatedAtStr string
		isStale := false
		if p.UpdatedAt > 0 {
			updated := time.UnixMilli(p.UpdatedAt).UTC()
			updatedAtStr = updated.Format(time.RFC3339)
			isStale = updated.Before(staleCutoff)
		}
		nodeCRN, added, err := appendVercelNode(batch, seen, "projects", "project", account, id, map[string]any{
			"name":       p.Name,
			"framework":  p.Framework,
			"updated_at": updatedAtStr,
			"stale":      isStale,
		})
		if err != nil {
			return err
		}
		if added && isStale {
			ageDays := int(now.Sub(time.UnixMilli(p.UpdatedAt)).Hours() / 24)
			batch.Findings = append(batch.Findings, &pb.Finding{
				Crn:                 nodeCRN,
				IsWaste:             true,
				RiskScore:           50,
				Reason:              fmt.Sprintf("Vercel project %q has not been updated in %d days", p.Name, ageDays),
				SuggestedAction:     "Archive or remove inactive Vercel project",
				ProjectedSavingsUsd: 0,
			})
		}
	}

	// 2. Preview deployments
	deployments, err := client.listCursor(ctx, "/v6/deployments", "deployments", url.Values{"target": {"preview"}, "limit": {"100"}})
	if err != nil {
		return err
	}
	for _, raw := range deployments {
		var d struct {
			UID     string `json:"uid"`
			Name    string `json:"name"`
			State   string `json:"state"`
			Created int64  `json:"created"`
			URL     string `json:"url"`
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			return fmt.Errorf("invalid vercel deployment: %w", err)
		}
		state := strings.ToUpper(strings.TrimSpace(d.State))
		createdAtStr := ""
		isStale := false
		if d.Created > 0 {
			created := time.UnixMilli(d.Created).UTC()
			createdAtStr = created.Format(time.RFC3339)
			isStale = created.Before(staleCutoff)
		}
		nodeCRN, added, err := appendVercelNode(batch, seen, "deployments", "preview-deployment", account, d.UID, map[string]any{
			"name":       d.Name,
			"state":      state,
			"url":        d.URL,
			"created_at": createdAtStr,
			"stale":      isStale,
		})
		if err != nil {
			return err
		}
		if added && (state == "ERROR" || isStale) {
			reason := fmt.Sprintf("Preview deployment %q is in ERROR state", d.Name)
			if state != "ERROR" {
				ageDays := int(now.Sub(time.UnixMilli(d.Created)).Hours() / 24)
				reason = fmt.Sprintf("Preview deployment %q is %d days old", d.Name, ageDays)
			}
			batch.Findings = append(batch.Findings, &pb.Finding{
				Crn:                 nodeCRN,
				IsWaste:             true,
				RiskScore:           40,
				Reason:              reason,
				SuggestedAction:     "Delete stale or failed preview deployment",
				ProjectedSavingsUsd: 0,
			})
		}
	}

	// 3. Domains
	domains, err := client.listCursor(ctx, "/v5/domains", "domains", url.Values{"limit": {"100"}})
	if err != nil {
		return err
	}
	for _, raw := range domains {
		var dom struct {
			Name     string `json:"name"`
			Verified bool   `json:"verified"`
		}
		if err := json.Unmarshal(raw, &dom); err != nil {
			return fmt.Errorf("invalid vercel domain: %w", err)
		}
		nodeCRN, added, err := appendVercelNode(batch, seen, "domains", "domain", account, dom.Name, map[string]any{
			"name":     dom.Name,
			"verified": dom.Verified,
		})
		if err != nil {
			return err
		}
		if added && !dom.Verified {
			batch.Findings = append(batch.Findings, &pb.Finding{
				Crn:                 nodeCRN,
				IsWaste:             true,
				RiskScore:           35,
				Reason:              fmt.Sprintf("Domain %q is unverified", dom.Name),
				SuggestedAction:     "Complete DNS verification or remove domain",
				ProjectedSavingsUsd: 0,
			})
		}
	}

	// 4. Aggregated team seat count only (zero member emails/PII emitted)
	if strings.TrimSpace(teamID) != "" {
		members, err := client.listCursor(ctx, "/v2/teams/"+url.PathEscape(teamID)+"/members", "members", url.Values{"limit": {"100"}})
		if err != nil {
			return err
		}
		if _, _, err := appendVercelNode(batch, seen, "team", "team-seat-summary", account, teamID+"-seats", map[string]any{
			"member_count": len(members),
			"pii_note":     "aggregated count only; member identities are intentionally omitted",
		}); err != nil {
			return err
		}
	}

	if len(batch.Nodes) == 0 && len(batch.Findings) == 0 {
		return nil
	}
	return send(batch)
}
