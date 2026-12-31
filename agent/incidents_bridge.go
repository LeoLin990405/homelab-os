package main

import "homelab-agent/internal/incidents"

type (
	IncidentSummary = incidents.IncidentSummary
	IncidentSnapshot = incidents.IncidentSnapshot
	IncidentReportInput = incidents.IncidentReportInput
	IncidentClaimInput = incidents.IncidentClaimInput
	IncidentUpdateInput = incidents.IncidentUpdateInput
	IncidentResolveInput = incidents.IncidentResolveInput
	IncidentBus = incidents.IncidentBus
	SmartInsightAction = incidents.SmartInsightAction
	SmartInsightItem   = incidents.SmartInsightItem
)

var globalIncidentBus = incidents.GlobalBus
