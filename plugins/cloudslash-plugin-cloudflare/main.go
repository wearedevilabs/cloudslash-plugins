// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package main

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	"github.com/hashicorp/go-plugin"
)

const (
	pluginName    = "cloudslash-plugin-cloudflare"
	pluginVersion = "0.1.0"
	providerName  = "cloudflare"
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

func resolveConfig(req *pb.ScanRequest) (token, accountID, baseURL string) {
	token = strings.TrimSpace(os.Getenv("CLOUDFLARE_API_TOKEN"))
	accountID = strings.TrimSpace(os.Getenv("CLOUDFLARE_ACCOUNT_ID"))
	baseURL = strings.TrimSpace(os.Getenv("CLOUDFLARE_API_BASE_URL"))
	if req != nil {
		if token == "" {
			token = strings.TrimSpace(req.Config["api_token"])
		}
		if accountID == "" {
			accountID = strings.TrimSpace(req.Config["account_id"])
		}
		if baseURL == "" {
			baseURL = strings.TrimSpace(req.Config["base_url"])
		}
	}
	return token, accountID, baseURL
}

func (p *Provider) PreflightCheck(ctx context.Context, _ *pb.PreflightRequest) (*pb.PreflightResponse, error) {
	token, _, baseURL := resolveConfig(nil)
	client := newCloudflareClient(token, baseURL)
	if err := client.verifyToken(ctx); err != nil {
		return &pb.PreflightResponse{Provider: providerName, Ok: false, Error: err.Error()}, nil
	}
	return &pb.PreflightResponse{Provider: providerName, Ok: true}, nil
}

func (p *Provider) Scan(req *pb.ScanRequest, stream pb.Provider_ScanServer) error {
	token, accountID, baseURL := resolveConfig(req)
	client := newCloudflareClient(token, baseURL)
	return scanCloudflare(stream.Context(), client, accountID, stream.Send)
}

func (p *Provider) ApplyQuarantine(ctx context.Context, req *pb.QuarantineRequest) (*pb.QuarantineResponse, error) {
	return &pb.QuarantineResponse{Success: false}, errors.New("cloudflare plugin supports read-only discovery; quarantine is not implemented")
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
