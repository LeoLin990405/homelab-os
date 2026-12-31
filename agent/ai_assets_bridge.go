package main

import (
	"context"

	"homelab-agent/internal/aiassets"
)

const aiAssetsBaselineNodeID = aiassets.BaselineNodeID

type (
	AIAssetClientInfo      = aiassets.AIAssetClientInfo
	AIAssetMCPEntry        = aiassets.AIAssetMCPEntry
	AIAssetSkillEntry      = aiassets.AIAssetSkillEntry
	AIAssetPluginEntry     = aiassets.AIAssetPluginEntry
	AIAssetsNodeSnapshot   = aiassets.AIAssetsNodeSnapshot
	AIMCPNodeState         = aiassets.AIMCPNodeState
	AIMCPCatalogRow        = aiassets.AIMCPCatalogRow
	AISkillNodeState       = aiassets.AISkillNodeState
	AISkillCatalogRow      = aiassets.AISkillCatalogRow
	AIPluginCatalogRow     = aiassets.AIPluginCatalogRow
	AIAssetsSummary        = aiassets.AIAssetsSummary
	AIAssetsFleetSnapshot  = aiassets.AIAssetsFleetSnapshot
	AIAssetsIngestResult   = aiassets.AIAssetsIngestResult
	AIAssetsStore          = aiassets.AIAssetsStore
	AIAssetsRecallRequest  = aiassets.AIAssetsRecallRequest
	AIAssetsRecallHit      = aiassets.AIAssetsRecallHit
	AIAssetsRecallResponse = aiassets.AIAssetsRecallResponse
)

var globalAIAssetsStore = aiassets.GlobalStore

func RecallAIAssets(ctx context.Context, dataDir string, snap AIAssetsFleetSnapshot, req AIAssetsRecallRequest, embedOverride string) (AIAssetsRecallResponse, error) {
	return aiassets.RecallAIAssets(ctx, dataDir, snap, req, embedOverride)
}
