// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package main

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	"github.com/hashicorp/go-plugin"
)

const (
	pluginName          = "cloudslash-plugin-stripe"
	pluginVersion       = "0.1.0"
	providerName        = "stripe"
	defaultLookbackDays = 30
)

type Provider struct {
	pb.UnimplementedProviderServer
}

func (p *Provider) Handshake(ctx context.Context, req *pb.HandshakeRequest) (*pb.HandshakeResponse, error) {
	return &pb.HandshakeResponse{Compatible: true, PluginVersion: pluginVersion}, nil
}

func (p *Provider) GetMetadata(context.Context, *pb.GetMetadataRequest) (*pb.GetMetadataResponse, error) {
	return &pb.GetMetadataResponse{
		PluginName:    pluginName,
		PluginVersion: pluginVersion,
		ProviderName:  providerName,
		Capabilities: []*pb.Capability{
			{Name: "discovery", Version: pluginVersion, Available: true},
		},
	}, nil
}

func resolveConfig(req *pb.ScanRequest) (apiKey, accountID, baseURL string, lookbackDays int) {
	apiKey = strings.TrimSpace(os.Getenv("STRIPE_API_KEY"))
	accountID = strings.TrimSpace(os.Getenv("STRIPE_ACCOUNT_ID"))
	baseURL = strings.TrimSpace(os.Getenv("STRIPE_API_BASE_URL"))
	lookbackDays = defaultLookbackDays
	if raw := strings.TrimSpace(os.Getenv("STRIPE_LOOKBACK_DAYS")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			lookbackDays = v
		}
	}
	if req != nil {
		if apiKey == "" {
			apiKey = strings.TrimSpace(req.Config["api_key"])
		}
		if accountID == "" {
			accountID = strings.TrimSpace(req.Config["account_id"])
		}
		if baseURL == "" {
			baseURL = strings.TrimSpace(req.Config["base_url"])
		}
		if raw := strings.TrimSpace(req.Config["lookback_days"]); raw != "" {
			if v, err := strconv.Atoi(raw); err == nil && v > 0 {
				lookbackDays = v
			}
		}
	}
	return apiKey, accountID, baseURL, lookbackDays
}

func (p *Provider) PreflightCheck(ctx context.Context, _ *pb.PreflightRequest) (*pb.PreflightResponse, error) {
	apiKey, _, baseURL, _ := resolveConfig(nil)
	client := newStripeClient(apiKey, baseURL)
	if err := client.checkBalance(ctx); err != nil {
		return &pb.PreflightResponse{Provider: providerName, Ok: false, Error: err.Error()}, nil
	}
	return &pb.PreflightResponse{Provider: providerName, Ok: true}, nil
}

func (p *Provider) Scan(req *pb.ScanRequest, stream pb.Provider_ScanServer) error {
	apiKey, accountID, baseURL, lookbackDays := resolveConfig(req)
	client := newStripeClient(apiKey, baseURL)
	return scanStripeFees(stream.Context(), client, accountID, lookbackDays, time.Now().UTC(), stream.Send)
}

func (p *Provider) ApplyQuarantine(ctx context.Context, req *pb.QuarantineRequest) (*pb.QuarantineResponse, error) {
	return &pb.QuarantineResponse{Success: false}, errors.New("stripe plugin supports read-only fee discovery; quarantine is not implemented")
}

func (p *Provider) CheckReversibility(ctx context.Context, req *pb.ReversibilityRequest) (*pb.ReversibilityProof, error) {
	return &pb.ReversibilityProof{Safe: false, Reason: "read-only discovery does not establish action reversibility"}, nil
}

func main() {
	plugin.Serve(&plugin.ServeConfig{
		HandshakeConfig: shared.Handshake,
		Plugins:         map[string]plugin.Plugin{"provider": &shared.ProviderPlugin{Impl: &Provider{}}},
		GRPCServer:      plugin.DefaultGRPCServer,
	})
}
