package main

import "homelab-agent/internal/traffic"

type (
	ClientEvent      = traffic.ClientEvent
	clientLiveTrack  = traffic.ClientLiveTrack
	ClientAuditStore struct {
		*traffic.ClientAuditStore
		mu       *traffic.RWMutex
		tracks   map[string]*clientLiveTrack
		events   []ClientEvent
		onEvents func([]ClientEvent)
	}
)

func NewClientAuditStoreWithMode(dataDir string, sqliteOnly bool) *ClientAuditStore {
	c := traffic.NewClientAuditStoreWithMode(dataDir, sqliteOnly)
	s := &ClientAuditStore{ClientAuditStore: c, mu: &c.Mu, tracks: c.Tracks, events: c.Events}
	c.Attach(func() { s.events = c.Events }, func() { c.Events, c.OnEvents = s.events, s.onEvents })
	return s
}
