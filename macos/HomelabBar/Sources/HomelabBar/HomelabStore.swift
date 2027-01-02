import AppKit
import Foundation
import UserNotifications

enum BarHealthLevel: Sendable {
    case loading
    case healthy
    case warning
    case critical
}

@MainActor
final class HomelabStore: ObservableObject {
    @Published var overview: V2OverviewResponse?
    @Published var egress: EgressAuditResponse?
    @Published var compute: ComputeCapacityResponse?
    @Published var lastUpdated: Date?
    @Published var errorMessage: String?
    @Published var actionToast: String?
    @Published var isRefreshing = false
    @Published var isProbingEgress = false
    @Published var isRunningAction = false

    private(set) var config: HomelabConfig?
    private var pollTask: Task<Void, Never>?
    private var lastEgressAt: Date = .distantPast
    private var lastComputeAt: Date = .distantPast
    private var notifiedAlertKeys: Set<String> = []
    private var session: URLSession

    init() {
        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 12
        cfg.timeoutIntervalForResource = 25
        cfg.waitsForConnectivity = false
        self.session = URLSession(configuration: cfg)

        switch HomelabConfig.load() {
        case .success(let loaded):
            self.config = loaded
            self.requestNotificationPermissionIfBundled()
            self.startPolling()
        case .failure(let err):
            self.errorMessage = err.localizedDescription
        }
    }

    deinit {
        pollTask?.cancel()
    }

    var baseURL: URL? { config?.baseURL }

    var healthLevel: BarHealthLevel {
        if config == nil { return .critical }
        guard let gw = overview?.gateway else {
            return errorMessage != nil ? .critical : .loading
        }
        if gw.wanOnline == false { return .critical }
        let alerts = overview?.alerts?.alerts ?? []
        if alerts.contains(where: { $0.severity == "critical" }) { return .critical }
        if !alerts.isEmpty { return .warning }
        return .healthy
    }

    static func isLogicalServiceOrPeripheral(_ node: FleetNodeSummary) -> Bool {
        let lowId = node.id.lowercased()
        if lowId.hasSuffix("-lancedb") || lowId.hasSuffix("-ilo") || lowId == "gatus" {
            return true
        }
        let group = (node.group ?? "").lowercased()
        if group.contains("手机") || group.contains("phone") || group == "iot" {
            return true
        }
        let tags = Set((node.tags ?? []).map { $0.lowercased() })
        let nonHostTags: Set<String> = ["phone", "mobile", "ios", "android", "iot"]
        return !tags.isDisjoint(with: nonHostTags)
    }

    var coreAlwaysOnNodes: [FleetNodeSummary] {
        (overview?.fleet?.nodes ?? []).filter {
            !Self.isLogicalServiceOrPeripheral($0) && ($0.powerMode ?? "").lowercased() != "on-demand"
        }
    }

    var onDemandHostNodes: [FleetNodeSummary] {
        (overview?.fleet?.nodes ?? []).filter {
            !Self.isLogicalServiceOrPeripheral($0) && ($0.powerMode ?? "").lowercased() == "on-demand"
        }
    }

    var menuBarTitle: String {
        guard let gw = overview?.gateway else {
            return errorMessage != nil ? "离线" : "…"
        }
        if gw.wanOnline == false {
            return "WAN!"
        }
        let core = coreAlwaysOnNodes
        if !core.isEmpty {
            let online = core.filter(\.online).count
            return "\(online)/\(core.count)"
        }
        let online = overview?.fleet?.online ?? gw.fleetOnline ?? 0
        let total = overview?.fleet?.total ?? gw.fleetTotal ?? 0
        if total > 0 {
            return "\(online)/\(total)"
        }
        return "OK"
    }

    var activeAlerts: [FleetAlert] {
        overview?.alerts?.alerts ?? []
    }

    var fleetPowerMode: String? {
        overview?.powerMode
    }

    func fleetNode(matchingProfile profile: String) -> FleetNodeSummary? {
        let key = profile.lowercased()
        return (overview?.fleet?.nodes ?? []).first { $0.id.lowercased() == key }
    }

    func isNASOnDemandStandby(_ nas: SpokeNASSnapshot) -> Bool {
        guard !nas.online, let node = fleetNode(matchingProfile: nas.profile) else { return false }
        return (node.powerMode ?? "").lowercased() == "on-demand"
    }

    var k3sFleetNodes: [FleetNodeSummary] {
        (overview?.fleet?.nodes ?? []).filter { node in
            let tags = Set((node.tags ?? []).map { $0.lowercased() })
            return tags.contains("k3s")
        }
    }

    var isK3sAllOnDemandStandby: Bool {
        let nodes = k3sFleetNodes
        guard !nodes.isEmpty else { return false }
        return nodes.allSatisfy { !$0.online && ($0.powerMode ?? "").lowercased() == "on-demand" }
    }

    var standbyNodes: [FleetNodeSummary] {
        let inlineNASIds = Set((overview?.spoke?.nas ?? []).map { $0.profile.lowercased() })
        return (overview?.fleet?.nodes ?? []).filter {
            !$0.online
                && ($0.powerMode ?? "").lowercased() == "on-demand"
                && !inlineNASIds.contains($0.id.lowercased())
                && Self.isWakeableNode($0)
        }
    }

    var coreRouters: [FleetNodeSummary] {
        let preferredOrder = ["modem-fttr", "r4s", "r6s", "datang"]
        let nodes = (overview?.fleet?.nodes ?? []).filter { node in
            let tags = Set((node.tags ?? []).map { $0.lowercased() })
            if tags.contains("ap") || tags.contains("switch") { return false }
            return tags.contains("router") || tags.contains("modem")
        }
        return nodes.sorted { a, b in
            let ia = preferredOrder.firstIndex(of: a.id) ?? 99
            let ib = preferredOrder.firstIndex(of: b.id) ?? 99
            return ia == ib ? a.name < b.name : ia < ib
        }
    }

    var runningJobs: [ManagedJobBrief] {
        (compute?.managedJobs ?? []).filter { $0.status == "running" }
    }

    var topIdleComputeNodes: [ComputeNodeBrief] {
        Array((compute?.recommended ?? []).prefix(3))
    }

    static func isWakeableNode(_ node: FleetNodeSummary) -> Bool {
        let group = (node.group ?? "").lowercased()
        if group.contains("手机") || group.contains("phone") { return false }
        let tags = Set((node.tags ?? []).map { $0.lowercased() })
        let nonWakeTags: Set<String> = ["phone", "mobile", "ios", "android", "iot", "ap", "modem", "router", "switch", "auto-discovered", "laptop"]
        if !tags.isDisjoint(with: nonWakeTags) { return false }
        let lowName = node.name.lowercased()
        if lowName.contains("iphone") || lowName.contains("ipad") || lowName.contains("macbook") || lowName.contains("mbp") {
            return false
        }
        return !(node.mac ?? "").isEmpty
    }

    var offlineAlwaysOnNodes: [FleetNodeSummary] {
        coreAlwaysOnNodes.filter { !$0.online }
    }

    var keyProxyGroups: [ProxyGroupSummary] {
        let all = overview?.proxy?.groups ?? []
        let preferred = ["auto", "ai", "ai-us"]
        var picked: [ProxyGroupSummary] = []
        for name in preferred {
            if let g = all.first(where: { $0.name == name }) {
                picked.append(g)
            }
        }
        if picked.isEmpty {
            return Array(all.prefix(3))
        }
        return picked
    }

    var localThermal: SpokeThermalHost? {
        let target = (config?.localThermalHost ?? "m5").lowercased()
        return overview?.spoke?.thermal?.first(where: { $0.host.lowercased() == target })
    }

    var onlineSpokes: [SpokePresence] {
        (overview?.spokes ?? []).filter { $0.online }
    }

    func startPolling() {
        pollTask?.cancel()
        pollTask = Task { [weak self] in
            while !Task.isCancelled {
                guard let self else { break }
                await self.refresh(forceEgress: false)
                try? await Task.sleep(for: .seconds(15))
            }
        }
    }

    func refresh(forceEgress: Bool = false) async {
        guard let cfg = config else { return }
        if isRefreshing && !forceEgress { return }
        isRefreshing = true
        defer { isRefreshing = false }

        do {
            let ov: V2OverviewResponse = try await getJSON(url: cfg.baseURL.appendingPathComponent("api/v2/overview"), token: cfg.token)
            self.overview = ov
            self.lastUpdated = Date()
            self.errorMessage = nil
            self.notifyNewCriticalAlerts(ov)
        } catch {
            self.errorMessage = "网关请求失败: \(error.localizedDescription)"
        }

        let needCompute = forceEgress || compute == nil || Date().timeIntervalSince(lastComputeAt) >= 30
        if needCompute {
            await refreshCompute()
        }

        let needEgress = forceEgress || egress == nil || Date().timeIntervalSince(lastEgressAt) >= 120
        if needEgress {
            await refreshEgress(force: forceEgress)
        }
    }

    func refreshCompute() async {
        guard let cfg = config else { return }
        let url = cfg.baseURL.appendingPathComponent("api/v2/compute/capacity")
        do {
            let cap: ComputeCapacityResponse = try await getJSON(url: url, token: cfg.token)
            self.compute = cap
            self.lastComputeAt = Date()
        } catch {
            // Non-fatal: older hub or transient timeout leaves previous snapshot intact.
        }
    }

    func refreshEgress(force: Bool) async {
        guard let cfg = config else { return }
        if isProbingEgress { return }
        isProbingEgress = true
        defer { isProbingEgress = false }

        var comps = URLComponents(url: cfg.baseURL.appendingPathComponent("api/v2/egress/audit"), resolvingAgainstBaseURL: false)
        if force {
            comps?.queryItems = [URLQueryItem(name: "refresh", value: "1")]
        }
        guard let url = comps?.url else { return }
        do {
            let audit: EgressAuditResponse = try await getJSON(url: url, token: cfg.token)
            self.egress = audit
            self.lastEgressAt = Date()
            if force {
                self.showToast("出口三路探针已刷新")
            }
        } catch {
            if force {
                self.showToast("出口探测失败: \(error.localizedDescription)")
            }
        }
    }

    func selectProxy(group: String, node: String) async {
        await runAction(
            action: "network.proxy_select",
            args: ["group": group, "node": node],
            successMessage: "策略组 \(group) → \(node)"
        )
    }

    func wakeNode(_ node: FleetNodeSummary) async {
        guard let mac = node.mac, !mac.isEmpty else {
            showToast("\(node.name) 未配置 MAC，无法发送 WoL")
            return
        }
        await runAction(
            action: "machine.wake",
            args: ["mac": mac, "nodeId": node.id],
            successMessage: "已发送 WoL 魔术包 → \(node.name)"
        )
    }

    func setLocalThermalPolicy(_ mode: String, label: String) async {
        let host = config?.localThermalHost ?? "m5"
        await runAction(
            action: "thermal.set_policy",
            args: ["host": host, "thermal": mode, "ttl": 120],
            successMessage: "\(host) 温控策略 → \(label) (120m)"
        )
    }

    func boostLocalFan(percent: Int) async {
        let host = config?.localThermalHost ?? "m5"
        await runAction(
            action: "fanctl.set",
            args: ["host": host, "percent": percent, "ttl": 1800],
            successMessage: "\(host) 风扇提速 → \(percent)% (30m)"
        )
    }

    func restoreLocalFanAuto() async {
        let host = config?.localThermalHost ?? "m5"
        await runAction(
            action: "fanctl.auto",
            args: ["host": host],
            successMessage: "\(host) 风扇已恢复自动温控"
        )
    }

    func copyToClipboard(_ value: String, label: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(value, forType: .string)
        showToast("已复制 \(label): \(value)")
    }

    func openWeb(path: String = "") {
        guard let base = config?.baseURL else { return }
        let target = path.isEmpty ? base : URL(string: base.absoluteString + path) ?? base
        NSWorkspace.shared.open(target)
    }

    func openExternal(_ urlString: String) {
        if let url = URL(string: urlString) {
            NSWorkspace.shared.open(url)
        }
    }

    private func runAction(action: String, args: [String: Any], successMessage: String) async {
        guard let cfg = config else { return }
        isRunningAction = true
        defer { isRunningAction = false }

        let url = cfg.baseURL.appendingPathComponent("api/v2/actions/run")
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("Bearer \(cfg.token)", forHTTPHeaderField: "Authorization")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("no-cache", forHTTPHeaderField: "Cache-Control")

        let payload: [String: Any] = ["action": action, "args": args]
        do {
            req.httpBody = try JSONSerialization.data(withJSONObject: payload, options: [])
            let (data, resp) = try await session.data(for: req)
            guard let http = resp as? HTTPURLResponse else {
                showToast("操作失败: 无效响应")
                return
            }
            if http.statusCode >= 200 && http.statusCode < 300 {
                showToast(successMessage)
                await refresh(forceEgress: false)
            } else {
                let errText = String(data: data, encoding: .utf8) ?? "HTTP \(http.statusCode)"
                showToast("操作拒绝 (\(http.statusCode)): \(errText.prefix(60))")
            }
        } catch {
            showToast("操作失败: \(error.localizedDescription)")
        }
    }

    private func getJSON<T: Decodable>(url: URL, token: String) async throws -> T {
        var req = URLRequest(url: url)
        req.httpMethod = "GET"
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        req.setValue("no-cache", forHTTPHeaderField: "Cache-Control")
        let (data, resp) = try await session.data(for: req)
        guard let http = resp as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
            let code = (resp as? HTTPURLResponse)?.statusCode ?? -1
            throw URLError(.badServerResponse, userInfo: [NSLocalizedDescriptionKey: "HTTP \(code)"])
        }
        return try JSONDecoder().decode(T.self, from: data)
    }

    private func showToast(_ message: String) {
        self.actionToast = message
        Task { [weak self] in
            try? await Task.sleep(for: .seconds(4))
            if self?.actionToast == message {
                self?.actionToast = nil
            }
        }
    }

    private func requestNotificationPermissionIfBundled() {
        guard Bundle.main.bundleIdentifier != nil else { return }
        UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound]) { _, _ in }
    }

    private func notifyNewCriticalAlerts(_ ov: V2OverviewResponse) {
        guard Bundle.main.bundleIdentifier != nil else { return }
        var currentCrit: Set<String> = []
        if ov.gateway?.wanOnline == false {
            currentCrit.insert("wan-down")
        }
        for a in ov.alerts?.alerts ?? [] where a.severity == "critical" {
            currentCrit.insert(a.id)
        }
        let fresh = currentCrit.subtracting(notifiedAlertKeys)
        notifiedAlertKeys = currentCrit
        guard !fresh.isEmpty else { return }

        let content = UNMutableNotificationContent()
        content.title = "Homelab 关键告警"
        if fresh.contains("wan-down") {
            content.body = "主路由 WAN 已断开，请检查家宽线路或切换热备。"
        } else if let first = (ov.alerts?.alerts ?? []).first(where: { fresh.contains($0.id) }) {
            content.body = "\(first.nodeName): \(first.detail)"
        } else {
            content.body = "检测到 \(fresh.count) 条新的关键告警。"
        }
        content.sound = .default
        let req = UNNotificationRequest(identifier: "homelab-\(UUID().uuidString)", content: content, trigger: nil)
        UNUserNotificationCenter.current().add(req)
    }
}
