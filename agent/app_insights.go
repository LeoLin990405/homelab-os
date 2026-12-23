package main

import "homelab-agent/internal/insights"

// Thin compatibility wrappers forwarding application insights to internal/insights.
type (
	AppCategoryDef     = insights.AppCategoryDef
	AppCategorySummary = insights.AppCategorySummary
	AppTimelineSlot    = insights.AppTimelineSlot
	AppInsightsPayload = insights.AppInsightsPayload
)
