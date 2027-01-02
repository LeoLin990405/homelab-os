import Foundation

struct V2OverviewResponse: Codable, Sendable {
    let gateway: GatewayOverview?
    let alerts: FleetAlertsResult?
    let fleet: FleetStatusResult?
    let proxy: ProxyStatusResult?
    let spoke: SpokeSnapshot?
    let spokes: [SpokePresence]?
    let powerMode: String?
}

struct GatewayOverview: Codable, Sendable {
    let host: String?
    let routerLabel: String?
    let cpuPct: Double?
    let tempC: Double?
    let memUsedGb: Double?
    let memTotalGb: Double?
    let wanOnline: Bool?
    let wanLatencyMs: Double?
    let wanUpMbps: Double?
    let wanDownMbps: Double?
    let onlineDevices: Int?
    let totalDevices: Int?
    let fleetOnline: Int?
    let fleetTotal: Int?
    let tailscaleOnline: Bool?
    let tailscalePeers: Int?
    let mihomoOnline: Bool?
    let mihomoVersion: String?
    let mihomoMode: String?
}

struct FleetAlertsResult: Codable, Sendable {
    let totalNodes: Int?
    let onlineNodes: Int?
    let alertCount: Int?
    let alerts: [FleetAlert]?
}

struct FleetAlert: Codable, Sendable, Identifiable, Hashable {
    let nodeId: String
    let nodeName: String
    let kind: String
    let severity: String
    let detail: String

    var id: String { "\(nodeId)-\(kind)-\(detail)" }
}

struct FleetStatusResult: Codable, Sendable {
    let total: Int?
    let online: Int?
    let alertCount: Int?
    let nodes: [FleetNodeSummary]?
}

struct FleetNodeSummary: Codable, Sendable, Identifiable {
    let id: String
    let name: String
    let role: String?
    let group: String?
    let tags: [String]?
    let host: String
    let mac: String?
    let powerMode: String?
    let webUrl: String?
    let online: Bool
    let latencyMs: Double?
    let tempC: Double?
    let maxTempC: Double?
    let failedUnits: Int?
}

struct ProxyStatusResult: Codable, Sendable {
    let online: Bool?
    let version: String?
    let mode: String?
    let connections: Int?
    let proxyRateMbps: Double?
    let directRateMbps: Double?
    let groups: [ProxyGroupSummary]?
}

struct ProxyGroupSummary: Codable, Sendable, Identifiable {
    let name: String
    let type: String?
    let now: String?
    let all: [String]?

    var id: String { name }
}

struct SpokePresence: Codable, Sendable, Identifiable {
    let id: String
    let online: Bool
    let capabilities: [String]?
}

struct SpokeSnapshot: Codable, Sendable {
    let source: String?
    let stale: Bool?
    let ageSec: Int?
    let nas: [SpokeNASSnapshot]?
    let k3s: SpokeK3sSnapshot?
    let thermal: [SpokeThermalHost]?
    let knowledge: SpokeKnowledgeSnapshot?
}

struct SpokeKnowledgeSnapshot: Codable, Sendable {
    let memfw: SpokeMemfwStatus?
    let qmd: SpokeQMDStatus?
    let qdrant: SpokeQdrantStatus?
    let lancedb: SpokeLanceDBStatus?
}

struct SpokeMemfwStatus: Codable, Sendable {
    let available: Bool?
    let memories: Int?
    let pendingCandidates: Int?
    let sessions: Int?
    let turns: Int?
    let authoritativeRows: Int?
}

struct SpokeQMDStatus: Codable, Sendable {
    let available: Bool?
    let activeDocs: Int?
    let vectorDocs: Int?
    let coveragePct: Double?
    let indexSizeMb: Double?
}

struct SpokeQdrantStatus: Codable, Sendable {
    let online: Bool?
    let points: Int?
}

struct SpokeLanceDBStatus: Codable, Sendable {
    let online: Bool?
    let sources: Int?
    let chunks: Int?
}

struct SpokeNASSnapshot: Codable, Sendable, Identifiable {
    let profile: String
    let name: String?
    let online: Bool
    let tempC: Double?
    let dockerRunning: Int?
    let dockerTotal: Int?
    let arrays: [SpokeNASArray]?

    var id: String { profile }
}

struct SpokeNASArray: Codable, Sendable {
    let name: String
    let usedPct: Double?
}

struct SpokeK3sSnapshot: Codable, Sendable {
    let online: Bool
    let nodeCount: Int?
    let readyNodes: Int?
    let totalPods: Int?
    let runningPods: Int?
    let unhealthyCount: Int?
}

struct SpokeThermalHost: Codable, Sendable, Identifiable {
    let host: String
    let driver: String?
    let cpuAvgC: Double?
    let cpuMaxC: Double?
    let gpuMaxC: Double?
    let boardMaxC: Double?
    let batteryMaxC: Double?
    let storageMaxC: Double?
    let fanRpm: Int?
    let fan2Rpm: Int?
    let policy: String?
    let hardGuard: String?

    var id: String { host }
}

struct ComputeCapacityResponse: Codable, Sendable {
    let ok: Bool?
    let summary: ComputeCapacitySummary?
    let recommended: [ComputeNodeBrief]?
    let managedJobs: [ManagedJobBrief]?
}

struct ComputeCapacitySummary: Codable, Sendable {
    let total: Int?
    let online: Int?
    let idle: Int?
    let busy: Int?
    let hot: Int?
}

struct ComputeNodeBrief: Codable, Sendable, Identifiable {
    let id: String
    let name: String
    let os: String?
    let status: String
    let idleScore: Int
    let memAvailGb: Double?
    let memTotalGb: Double?
    let tempC: Double?
}

struct ManagedJobBrief: Codable, Sendable, Identifiable {
    let id: String
    let host: String
    let hostName: String?
    let label: String?
    let cmd: String
    let status: String
    let durationMs: Int64?
}

struct EgressAuditResponse: Codable, Sendable {
    let checkedAt: Int64?
    let lanes: [EgressLane]?
    let targets: [EgressTarget]?
    let guardrails: EgressGuardrails?
}

struct EgressLane: Codable, Sendable, Identifiable {
    let id: String
    let label: String
    let online: Bool
    let ip: String?
    let country: String?
    let countryCode: String?
    let city: String?
    let asn: Int?
    let org: String?
    let isp: String?
    let ipType: String?
    let purityScore: Int?
    let grade: String?
    let colo: String?
    let latencyMs: Double?
    let error: String?
}

struct EgressTarget: Codable, Sendable, Identifiable {
    let name: String
    let lane: String
    let url: String
    let reachable: Bool
    let httpStatus: Int?
    let latencyMs: Double?
    let riskFlag: String?
    let error: String?

    var id: String { "\(lane)-\(name)" }
}

struct EgressGuardrails: Codable, Sendable {
    let stunReject: Bool?
    let resiConfigured: Bool?
    let resiProxyListening: Bool?
    let failoverCronActive: Bool?
    let peerWatchActive: Bool?
    let weeklyAuditActive: Bool?
}

struct ActionRunResponse: Codable, Sendable {
    let id: String?
    let action: String?
    let status: String?
    let error: String?
}
