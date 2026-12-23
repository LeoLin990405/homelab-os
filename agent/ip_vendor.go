package main

import (
	"context"
	"homelab-agent/internal/traffic"
)

type IPVendorInfo = traffic.IPVendorInfo
type IPVendorResolver struct {
	*traffic.IPVendorResolver
	corrupt bool
}

func NewIPVendorResolver(dataDir string) *IPVendorResolver {
	r := traffic.NewIPVendorResolver(dataDir)
	return &IPVendorResolver{IPVendorResolver: r, corrupt: r.Corrupt()}
}
func (r *IPVendorResolver) Run(ctx context.Context, tc *TrafficCollector) {
	if tc != nil {
		r.IPVendorResolver.Run(ctx, tc.Collector)
	}
}
