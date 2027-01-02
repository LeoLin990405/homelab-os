import SwiftUI

struct MenuPopoverView: View {
    @ObservedObject var store: HomelabStore

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            headerSection

            if let toast = store.actionToast {
                HStack(spacing: 6) {
                    Image(systemName: "checkmark.circle.fill")
                        .foregroundStyle(.green)
                    Text(toast)
                        .font(.caption)
                        .lineLimit(2)
                    Spacer()
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(.quaternary.opacity(0.6), in: RoundedRectangle(cornerRadius: 6))
            }

            if let err = store.errorMessage {
                HStack(spacing: 6) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .foregroundStyle(.red)
                    Text(err)
                        .font(.caption)
                        .foregroundStyle(.red)
                        .lineLimit(2)
                    Spacer()
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(Color.red.opacity(0.1), in: RoundedRectangle(cornerRadius: 6))
            }

            if !store.activeAlerts.isEmpty {
                Divider()
                alertsSection
            }

            Divider()
            egressSection

            if !store.keyProxyGroups.isEmpty {
                Divider()
                proxyGroupsSection
            }

            if !store.coreRouters.isEmpty {
                Divider()
                routersSection
            }

            if !store.topIdleComputeNodes.isEmpty || !store.runningJobs.isEmpty {
                Divider()
                computeSection
            }

            Divider()
            infraSection

            if store.localThermal != nil {
                Divider()
                thermalSection
            }

            Divider()
            footerSection
        }
        .padding(14)
        .frame(width: 392)
        .task {
            await store.refresh(forceEgress: false)
        }
    }

    private var headerSection: some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack(alignment: .center, spacing: 8) {
                Circle()
                    .fill(statusColor)
                    .frame(width: 8, height: 8)
                Text(store.overview?.gateway?.routerLabel ?? "HomelabOS")
                    .font(.headline)
                Spacer()
                if let gw = store.overview?.gateway {
                    let core = store.coreAlwaysOnNodes
                    let onDemand = store.onDemandHostNodes
                    if !core.isEmpty {
                        let coreOnline = core.filter(\.online).count
                        let odOnline = onDemand.filter(\.online).count
                        Text(onDemand.isEmpty
                             ? "常驻 \(coreOnline)/\(core.count)"
                             : "常驻 \(coreOnline)/\(core.count) · 按需 \(odOnline)/\(onDemand.count)")
                            .font(.caption.monospacedDigit().weight(.semibold))
                            .foregroundStyle(.secondary)
                    } else {
                        Text("\(store.overview?.fleet?.online ?? gw.fleetOnline ?? 0)/\(store.overview?.fleet?.total ?? gw.fleetTotal ?? 0) 在线")
                            .font(.caption.monospacedDigit().weight(.semibold))
                            .foregroundStyle(.secondary)
                    }
                }
                Button {
                    Task { await store.refresh(forceEgress: false) }
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.caption)
                        .rotationEffect(.degrees(store.isRefreshing ? 360 : 0))
                }
                .buttonStyle(.borderless)
                .help("刷新全网状态")
            }

            if let gw = store.overview?.gateway {
                HStack(spacing: 10) {
                    Text(String(format: "↑ %.1fM", gw.wanUpMbps ?? 0))
                        .foregroundStyle(.blue)
                    Text(String(format: "↓ %.1fM", gw.wanDownMbps ?? 0))
                        .foregroundStyle(.green)
                    if let lat = gw.wanLatencyMs {
                        Text(String(format: "%.0fms", lat))
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    if let pm = store.fleetPowerMode, !pm.isEmpty {
                        Text(powerModeLabel(pm))
                            .font(.caption2.weight(.semibold))
                            .padding(.horizontal, 5)
                            .padding(.vertical, 1)
                            .background(powerModeColor(pm).opacity(0.16), in: RoundedRectangle(cornerRadius: 4))
                            .foregroundStyle(powerModeColor(pm))
                    }
                    let spokeOnline = !store.onlineSpokes.isEmpty
                    Label(spokeOnline ? "Spoke 在线" : "Spoke 离线", systemImage: spokeOnline ? "bolt.fill" : "bolt.slash")
                        .font(.caption2)
                        .foregroundStyle(spokeOnline ? .green : .orange)
                }
                .font(.caption.monospacedDigit())
            }
        }
    }

    private var alertsSection: some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack {
                Label("活动告警 (\(store.activeAlerts.count))", systemImage: "exclamationmark.triangle.fill")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.orange)
                Spacer()
            }
            ForEach(store.activeAlerts.prefix(4)) { alert in
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Circle()
                        .fill(alert.severity == "critical" ? Color.red : Color.orange)
                        .frame(width: 6, height: 6)
                    Text(alert.nodeName)
                        .font(.caption.weight(.medium))
                        .lineLimit(1)
                    Spacer()
                    Text(alert.detail)
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(alert.severity == "critical" ? .red : .orange)
                        .lineLimit(1)
                }
            }
        }
    }

    private var egressSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Label("三路出口 · Coffee IP", systemImage: "globe.asia.australia")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
                Spacer()
                if let g = store.egress?.guardrails, g.stunReject == true {
                    Text("STUN 拦截")
                        .font(.caption2)
                        .foregroundStyle(.green)
                }
                Button {
                    Task { await store.refreshEgress(force: true) }
                } label: {
                    Text(store.isProbingEgress ? "探测中…" : "重测")
                        .font(.caption2)
                }
                .buttonStyle(.borderless)
                .disabled(store.isProbingEgress)
            }

            if let lanes = store.egress?.lanes, !lanes.isEmpty {
                ForEach(lanes) { lane in
                    Button {
                        if let ip = lane.ip, !ip.isEmpty {
                            store.copyToClipboard(ip, label: shortLaneLabel(lane.id))
                        }
                    } label: {
                        HStack(spacing: 6) {
                            Circle()
                                .fill(lane.online ? Color.green : Color.red)
                                .frame(width: 6, height: 6)
                            Text(shortLaneLabel(lane.id))
                                .font(.caption.weight(.medium))
                                .frame(width: 64, alignment: .leading)
                            Text(lane.ip ?? "未获取")
                                .font(.caption.monospacedDigit())
                                .foregroundStyle(.primary)
                                .lineLimit(1)
                            Spacer()
                            if let colo = lane.colo, !colo.isEmpty {
                                Text(colo)
                                    .font(.caption2.monospaced())
                                    .foregroundStyle(.secondary)
                            }
                            if let rtt = lane.latencyMs {
                                Text("\(Int(rtt))ms")
                                    .font(.caption2.monospacedDigit())
                                    .foregroundStyle(.secondary)
                            }
                            if let grade = lane.grade {
                                Text(grade)
                                    .font(.caption2.weight(.bold).monospaced())
                                    .padding(.horizontal, 5)
                                    .padding(.vertical, 1)
                                    .background(gradeColor(grade).opacity(0.16), in: RoundedRectangle(cornerRadius: 4))
                                    .foregroundStyle(gradeColor(grade))
                            }
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .help("点击复制公网 IP")
                }
            } else {
                Text("正在获取三路出口画像…")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private var proxyGroupsSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Label("sing-box 策略快切", systemImage: "arrow.triangle.branch")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
                Spacer()
                if let mode = store.overview?.proxy?.mode {
                    Text(mode.uppercased())
                        .font(.caption2.monospaced())
                        .foregroundStyle(.secondary)
                }
            }
            ForEach(store.keyProxyGroups) { group in
                HStack {
                    Text(group.name)
                        .font(.caption.monospaced().weight(.medium))
                        .frame(width: 48, alignment: .leading)
                    Spacer()
                    Menu {
                        ForEach(group.all ?? [], id: \.self) { option in
                            Button {
                                Task { await store.selectProxy(group: group.name, node: option) }
                            } label: {
                                if option == group.now {
                                    Label(option, systemImage: "checkmark")
                                } else {
                                    Text(option)
                                }
                            }
                        }
                    } label: {
                        HStack(spacing: 4) {
                            Text(group.now ?? "-")
                                .font(.caption.monospaced())
                                .lineLimit(1)
                            Image(systemName: "chevron.up.chevron.down")
                                .font(.caption2)
                        }
                        .padding(.horizontal, 8)
                        .padding(.vertical, 3)
                        .background(.quaternary.opacity(0.7), in: RoundedRectangle(cornerRadius: 5))
                    }
                    .menuStyle(.borderlessButton)
                    .fixedSize()
                }
            }
        }
    }

    private var infraSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label("核心集群 · NAS & K3s", systemImage: "externaldrive.connected.to.line.below")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.secondary)

            if let k3s = store.overview?.spoke?.k3s {
                let k3sStandby = !k3s.online && store.isK3sAllOnDemandStandby
                HStack {
                    Circle()
                        .fill(k3s.online ? Color.green : (k3sStandby ? Color.secondary.opacity(0.6) : Color.red))
                        .frame(width: 6, height: 6)
                    Text("K3s 集群")
                        .font(.caption.weight(.medium))
                        .foregroundStyle(k3sStandby ? .secondary : .primary)
                    Spacer()
                    if k3sStandby {
                        let total = max(k3s.nodeCount ?? 0, store.k3sFleetNodes.count)
                        Text("按需休眠 · 0/\(total) 节点")
                            .font(.caption2.monospacedDigit())
                            .foregroundStyle(.secondary)
                    } else if !k3s.online {
                        Text("离线")
                            .font(.caption2)
                            .foregroundStyle(.red)
                    } else {
                        Text("\(k3s.readyNodes ?? 0)/\(k3s.nodeCount ?? 0) 节点 · \(k3s.runningPods ?? 0)/\(k3s.totalPods ?? 0) Pod")
                            .font(.caption2.monospacedDigit())
                            .foregroundStyle(.secondary)
                    }
                }
            }

            if let kn = store.overview?.spoke?.knowledge {
                HStack {
                    Circle()
                        .fill((kn.qmd?.available == true || kn.memfw?.available == true) ? Color.green : Color.orange)
                        .frame(width: 6, height: 6)
                    Text("知识库 & 记忆")
                        .font(.caption.weight(.medium))
                    Spacer()
                    Text("QMD \(kn.qmd?.activeDocs ?? 0) 篇 · 记忆 \(kn.memfw?.memories ?? 0) · 候选 \(kn.memfw?.pendingCandidates ?? 0)")
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }

            ForEach(store.overview?.spoke?.nas ?? []) { nas in
                let isStandby = store.isNASOnDemandStandby(nas)
                let fleetMatch = store.fleetNode(matchingProfile: nas.profile)
                HStack {
                    Circle()
                        .fill(nas.online ? Color.green : (isStandby ? Color.secondary.opacity(0.6) : Color.red))
                        .frame(width: 6, height: 6)
                    Text(nas.name ?? nas.profile.uppercased())
                        .font(.caption.weight(.medium))
                        .foregroundStyle(isStandby ? .secondary : .primary)
                    Spacer()
                    if isStandby {
                        if let node = fleetMatch, let mac = node.mac, !mac.isEmpty {
                            Text("按需休眠")
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                            Button("WoL 唤醒") {
                                Task { await store.wakeNode(node) }
                            }
                            .font(.caption2)
                            .buttonStyle(.bordered)
                            .controlSize(.mini)
                        } else {
                            Text("按需休眠")
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                        }
                    } else {
                        HStack(spacing: 8) {
                            if let temp = nas.tempC {
                                Text("\(Int(temp))°C")
                            }
                            if let run = nas.dockerRunning, let tot = nas.dockerTotal {
                                Text("\(run)/\(tot) 容器")
                            }
                            if let arr = nas.arrays?.first, let pct = arr.usedPct {
                                Text(String(format: "%.0f%%", pct))
                            }
                        }
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(.secondary)
                    }
                }
            }

            ForEach(store.standbyNodes) { node in
                HStack {
                    Circle()
                        .fill(Color.secondary.opacity(0.6))
                        .frame(width: 6, height: 6)
                    Text(node.name)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    Spacer()
                    if let mac = node.mac, !mac.isEmpty {
                        Button("WoL 唤醒") {
                            Task { await store.wakeNode(node) }
                        }
                        .font(.caption2)
                        .buttonStyle(.bordered)
                        .controlSize(.mini)
                    } else {
                        Text("按需休眠")
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                    }
                }
            }
        }
    }

    private var routersSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Label("全屋路由链路", systemImage: "point.3.connected.trianglepath.dotted")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
                Spacer()
                Button("全景拓扑") {
                    store.openWeb(path: "/topology")
                }
                .font(.caption2)
                .buttonStyle(.borderless)
            }

            HStack(spacing: 6) {
                ForEach(store.coreRouters) { rt in
                    Button {
                        store.openWeb(path: "/machines?machine=\(rt.id)")
                    } label: {
                        HStack(spacing: 4) {
                            Circle()
                                .fill(rt.online ? Color.green : Color.red)
                                .frame(width: 6, height: 6)
                            Text(shortRouterLabel(rt))
                                .font(.caption2.weight(.medium))
                                .lineLimit(1)
                            if let lat = rt.latencyMs, rt.online {
                                Text("\(Int(lat.rounded()))ms")
                                    .font(.caption2.monospacedDigit())
                                    .foregroundStyle(.secondary)
                            }
                        }
                        .padding(.horizontal, 6)
                        .padding(.vertical, 3)
                        .background(.quaternary.opacity(0.6), in: RoundedRectangle(cornerRadius: 5))
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    private var computeSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Label("算力空闲推荐", systemImage: "cpu")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
                if let idle = store.compute?.summary?.idle, let on = store.compute?.summary?.online {
                    Text("\(idle)/\(on) 空闲")
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(.green)
                }
                Spacer()
                if !store.runningJobs.isEmpty {
                    Text("运行中 \(store.runningJobs.count) 作业")
                        .font(.caption2.weight(.medium))
                        .foregroundStyle(.blue)
                }
                Button("调度") {
                    store.openWeb(path: "/docker?tab=compute")
                }
                .font(.caption2)
                .buttonStyle(.borderless)
            }

            HStack(spacing: 6) {
                ForEach(store.topIdleComputeNodes) { node in
                    Button {
                        store.openWeb(path: "/docker?tab=compute")
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            HStack(spacing: 4) {
                                Text(shortComputeLabel(node))
                                    .font(.caption2.weight(.semibold))
                                    .lineLimit(1)
                                Spacer(minLength: 2)
                                Text("\(node.idleScore)")
                                    .font(.caption2.weight(.bold).monospacedDigit())
                                    .foregroundStyle(.green)
                            }
                            if let free = node.memAvailGb, free > 0 {
                                Text(String(format: "可用 %.1fG", free))
                                    .font(.caption2.monospacedDigit())
                                    .foregroundStyle(.secondary)
                            }
                        }
                        .padding(.horizontal, 7)
                        .padding(.vertical, 4)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(.quaternary.opacity(0.55), in: RoundedRectangle(cornerRadius: 5))
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    private var thermalSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let th = store.localThermal {
                HStack {
                    Label("本机温控 (\(th.host))", systemImage: "thermometer.medium")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.secondary)
                    if th.hardGuard == "triggered" {
                        Text("保护")
                            .font(.caption2.weight(.semibold))
                            .padding(.horizontal, 4)
                            .padding(.vertical, 1)
                            .background(Color.orange.opacity(0.18), in: RoundedRectangle(cornerRadius: 4))
                            .foregroundStyle(.orange)
                    }
                    Spacer()
                    HStack(spacing: 6) {
                        if let avg = th.cpuAvgC {
                            Text("均 \(Int(avg.rounded()))°C")
                        } else if let cpu = th.cpuMaxC {
                            Text("CPU \(Int(cpu.rounded()))°C")
                        }
                        if let rpm = th.fanRpm {
                            Text("\(rpm) RPM")
                                .foregroundStyle(rpm >= 3000 ? .blue : .secondary)
                        }
                    }
                    .font(.caption2.monospacedDigit())
                    .foregroundStyle(.secondary)
                }

                HStack(spacing: 5) {
                    thermalButton("均衡", mode: "server_balanced", active: th.policy == "server_balanced")
                    thermalButton("重算", mode: "heavy_compute", active: th.policy == "heavy_compute")
                    thermalButton("静音", mode: "meeting_quiet", active: th.policy == "meeting_quiet")
                    Button {
                        Task { await store.boostLocalFan(percent: 75) }
                    } label: {
                        Text("提速")
                            .font(.caption)
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(store.isRunningAction)
                    .help("硬件风扇 75% 提速 30 分钟")
                    Button {
                        Task { await store.restoreLocalFanAuto() }
                    } label: {
                        Text("自动")
                            .font(.caption)
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(store.isRunningAction)
                    .help("恢复系统自动风扇曲线")
                }
            }
        }
    }

    @ViewBuilder
    private func thermalButton(_ title: String, mode: String, active: Bool) -> some View {
        if active {
            Button {
                Task { await store.setLocalThermalPolicy(mode, label: title) }
            } label: {
                Text(title)
                    .font(.caption.weight(.semibold))
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.small)
            .disabled(store.isRunningAction)
        } else {
            Button {
                Task { await store.setLocalThermalPolicy(mode, label: title) }
            } label: {
                Text(title)
                    .font(.caption)
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.bordered)
            .controlSize(.small)
            .disabled(store.isRunningAction)
        }
    }

    private var footerSection: some View {
        HStack(spacing: 10) {
            Button {
                store.openWeb()
            } label: {
                Label("控制台", systemImage: "macwindow")
                    .font(.caption)
            }
            .buttonStyle(.borderless)

            Button {
                store.openWeb(path: "/topology")
            } label: {
                Label("拓扑", systemImage: "network")
                    .font(.caption)
            }
            .buttonStyle(.borderless)

            Button {
                store.openWeb(path: "/egress")
            } label: {
                Label("出口", systemImage: "globe")
                    .font(.caption)
            }
            .buttonStyle(.borderless)

            Spacer()

            if let updated = store.lastUpdated {
                Text(updated, style: .time)
                    .font(.caption2.monospacedDigit())
                    .foregroundStyle(.tertiary)
            }

            Button("退出") {
                NSApplication.shared.terminate(nil)
            }
            .font(.caption)
            .buttonStyle(.borderless)
            .foregroundStyle(.secondary)
        }
    }

    private func shortRouterLabel(_ rt: FleetNodeSummary) -> String {
        switch rt.id {
        case "modem-fttr": return "FTTR"
        case "r4s": return "R4S"
        case "r6s": return "R6S"
        case "datang": return "大唐"
        default: return rt.id.uppercased()
        }
    }

    private func shortComputeLabel(_ n: ComputeNodeBrief) -> String {
        switch n.id {
        case "nucbox": return "Omarchy"
        case "n305": return "N305"
        case "ha500": return "HA500"
        case "gen8": return "Gen8"
        case "flash": return "Flash"
        case "xiaobao": return "小宝"
        case "m4a": return "M4a"
        case "m5": return "M5"
        case "vps-kimi": return "Kimi HK"
        case "vps-hostodo": return "Hostodo"
        case "vps-bwg": return "BWG"
        default: return n.id
        }
    }

    private func powerModeLabel(_ mode: String) -> String {
        switch mode.lowercased() {
        case "low-power": return "省电"
        case "performance": return "性能"
        case "balanced": return "均衡"
        default: return mode
        }
    }

    private func powerModeColor(_ mode: String) -> Color {
        switch mode.lowercased() {
        case "low-power": return .mint
        case "performance": return .orange
        default: return .blue
        }
    }

    private var statusColor: Color {
        switch store.healthLevel {
        case .loading: return .secondary
        case .healthy: return .green
        case .warning: return .orange
        case .critical: return .red
        }
    }

    private func shortLaneLabel(_ id: String) -> String {
        switch id {
        case "direct": return "家宽直连"
        case "proxy": return "VPS 代理"
        case "residential": return "住宅 :7899"
        default: return id
        }
    }

    private func gradeColor(_ grade: String) -> Color {
        switch grade.uppercased() {
        case "A": return .green
        case "B": return .blue
        default: return .orange
        }
    }
}
