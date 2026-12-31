package main

import (
	"context"
	"time"

	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/models"
)

type (
	ModelEngineInfo = models.ModelEngineInfo
	LoadedModelInfo = models.LoadedModelInfo
	ModelCallerInfo = models.ModelCallerInfo
	ModelCallEvent = models.ModelCallEvent
	ModelAnomaly = models.ModelAnomaly
	ModelGPULease = models.ModelGPULease
	ModelGPUWaiter = models.ModelGPUWaiter
	ModelGPUBudget = models.ModelGPUBudget
	ModelNodeCoolingPolicy = models.ModelNodeCoolingPolicy
	ModelNodeCoolingEvent = models.ModelNodeCoolingEvent
	ModelNodeCoolingAuto = models.ModelNodeCoolingAuto
	ModelNodeCoolingTelemetry = models.ModelNodeCoolingTelemetry
	ModelNodeSnapshot = models.ModelNodeSnapshot
	ModelFleetSummary = models.ModelFleetSummary
	ModelFleetSnapshot = models.ModelFleetSnapshot
	ModelIngestResult = models.ModelIngestResult
	ModelMonitorStore = models.ModelMonitorStore
	ModelComputeGuardrails = models.ModelComputeGuardrails
	ModelRouteTarget = models.ModelRouteTarget
	ModelRouteLane = models.ModelRouteLane
	ModelRoutingPolicy = models.ModelRoutingPolicy
	ModelRouteRequest = models.ModelRouteRequest
	ModelRouteCandidateEval = models.ModelRouteCandidateEval
	ModelRouteDecision = models.ModelRouteDecision
	ModelLaneLiveStatus = models.ModelLaneLiveStatus
	ModelRouteEvent = models.ModelRouteEvent
	ModelConnectedClient = models.ModelConnectedClient
	ModelActionRequest = models.ModelActionRequest
	ModelActionResult = models.ModelActionResult
)

var (
	globalModelMonitor      = models.GlobalMonitor
	globalModelPolicy       = models.GlobalPolicy
	globalModelRouteHistory = models.GlobalRouteHistory
)

func buildLiveRoutingSummary(fleet ModelFleetSnapshot, pol ModelRoutingPolicy, now time.Time) []ModelLaneLiveStatus {
	return models.BuildLiveRoutingSummary(fleet, pol, now)
}

func EvaluateModelRoute(req ModelRouteRequest, fleet ModelFleetSnapshot, pol ModelRoutingPolicy, now time.Time) ModelRouteDecision {
	return models.EvaluateModelRoute(req, fleet, pol, now)
}

func ExecuteModelAction(ctx context.Context, dataDir string, req ModelActionRequest, ollamaBaseOverride string) (ModelActionResult, error) {
	return models.ExecuteModelAction(ctx, dataDir, req, ollamaBaseOverride)
}

func ExecuteCoolerModelAction(ctx context.Context, bus *cp.ActionBus, req ModelActionRequest, actorLabel string) (ModelActionResult, error) {
	return models.ExecuteCoolerModelAction(ctx, bus, req, actorLabel)
}

func ExecuteCoolerPolicyAction(ctx context.Context, bus *cp.ActionBus, req ModelActionRequest, actorLabel string) (ModelActionResult, error) {
	return models.ExecuteCoolerPolicyAction(ctx, bus, req, actorLabel)
}

func ExecuteCoolingSynergyAction(ctx context.Context, bus *cp.ActionBus, req ModelActionRequest, actorLabel string) (ModelActionResult, error) {
	return models.ExecuteCoolingSynergyAction(ctx, bus, req, actorLabel)
}

func ExecuteInternalFanAction(ctx context.Context, bus *cp.ActionBus, req ModelActionRequest, actorLabel string) (ModelActionResult, error) {
	return models.ExecuteInternalFanAction(ctx, bus, req, actorLabel)
}

func ExecuteDisplaySleepAction(ctx context.Context, bus *cp.ActionBus, req ModelActionRequest, actorLabel string) (ModelActionResult, error) {
	return models.ExecuteDisplaySleepAction(ctx, bus, req, actorLabel)
}
