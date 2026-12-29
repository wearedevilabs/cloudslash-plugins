// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func floatPtr(v float64) *float64 { return &v }

func TestBuildScanResponseSetsNodeCostAndInlineFinding(t *testing.T) {
	resp, err := buildScanResponse(scriptOutput{
		Provider: "saas",
		Account:  "acme",
		Resources: []scriptResource{
			{
				ID:              "seat-1",
				Type:            "saas-seat",
				Service:         "figma",
				Region:          "global",
				CostMonthly:     45.0,
				IsWaste:         true,
				WasteReason:     "Inactive for 90 days",
				SuggestedAction: "Reclaim license",
				Tags:            map[string]string{"env": "prod"},
			},
			{
				ID:          "seat-2",
				Type:        "saas-seat",
				Service:     "figma",
				Region:      "global",
				CostMonthly: 45.0,
			},
		},
	})
	if err != nil {
		t.Fatalf("buildScanResponse: %v", err)
	}
	if len(resp.Nodes) != 2 {
		t.Fatalf("got %d nodes, want 2", len(resp.Nodes))
	}
	if resp.Nodes[0].Cost != 45.0 || resp.Nodes[1].Cost != 45.0 {
		t.Fatalf("expected node costs set to 45.0, got %v, %v", resp.Nodes[0].Cost, resp.Nodes[1].Cost)
	}
	var props map[string]any
	if err := json.Unmarshal(resp.Nodes[0].Properties, &props); err != nil {
		t.Fatal(err)
	}
	if props["is_waste"] != true || props["waste_reason"] != "Inactive for 90 days" {
		t.Fatalf("expected waste fields in properties, got %+v", props)
	}
	if len(resp.Findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(resp.Findings))
	}
	f := resp.Findings[0]
	if !f.IsWaste || f.RiskScore != 50 || f.ProjectedSavingsUsd != 45.0 || f.Reason != "Inactive for 90 days" {
		t.Fatalf("unexpected finding: %+v", f)
	}
}

func TestBuildScanResponseTopLevelFindingsOverrideAndValidate(t *testing.T) {
	resp, err := buildScanResponse(scriptOutput{
		Provider: "gpu",
		Account:  "node-1",
		Resources: []scriptResource{
			{
				ID:          "gpu-0",
				Type:        "gpu",
				Service:     "nvidia-smi",
				Region:      "local",
				CostMonthly: 100.0,
				IsWaste:     true,
				WasteReason: "inline reason",
			},
		},
		Findings: []scriptFinding{
			{
				ResourceID:          "gpu-0",
				IsWaste:             true,
				RiskScore:           85,
				Reason:              "override reason",
				SuggestedAction:     "Stop idle GPU",
				ProjectedSavingsUSD: floatPtr(75.0),
				Annotations:         map[string]string{"source": "nvml"},
			},
		},
	})
	if err != nil {
		t.Fatalf("buildScanResponse: %v", err)
	}
	if len(resp.Findings) != 1 {
		t.Fatalf("expected deduplicated finding, got %d", len(resp.Findings))
	}
	f := resp.Findings[0]
	if f.Reason != "override reason" || f.RiskScore != 85 || f.ProjectedSavingsUsd != 75.0 || f.Annotations["source"] != "nvml" {
		t.Fatalf("unexpected overridden finding: %+v", f)
	}

	_, err = buildScanResponse(scriptOutput{
		Provider: "gpu",
		Account:  "node-1",
		Findings: []scriptFinding{{ResourceID: "missing-id", IsWaste: true}},
	})
	if err == nil || !strings.Contains(err.Error(), "unknown resource_id") {
		t.Fatalf("expected unknown resource_id error, got %v", err)
	}

	_, err = buildScanResponse(scriptOutput{
		Provider: "gpu",
		Account:  "node-1",
		Findings: []scriptFinding{{CRN: "not-a-crn", IsWaste: true}},
	})
	if err == nil || !strings.Contains(err.Error(), "invalid crn") {
		t.Fatalf("expected invalid crn error, got %v", err)
	}
}
