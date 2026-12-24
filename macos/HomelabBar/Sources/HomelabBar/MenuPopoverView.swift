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
                    Text("\(store.overview?.fleet?.online ?? gw.fleetOnline ?? 0)/\(store.overview?.fleet?.total ?? gw.fleetTotal ?? 0) 在线")
                        .font(.caption.monospacedDigit().weight(.semibold))
                        .foregroundStyle(.secondary)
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
                HStack {
                    Circle()
                        .fill(k3s.online ? Color.green : Color.red)
                        .frame(width: 6, height: 6)
                    Text("K3s 集群")
                        .font(.caption.weight(.medium))
                    Spacer()
                    Text("\(k3s.readyNodes ?? 0)/\(k3s.nodeCount ?? 0) 节点 · \(k3s.runningPods ?? 0)/\(k3s.totalPods ?? 0) Pod")
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(.secondary)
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
                HStack {
                    Circle()
                        .fill(nas.online ? Color.green : Color.red)
                        .frame(width: 6, height: 6)
                    Text(nas.name ?? nas.profile.uppercased())
                        .font(.caption.weight(.medium))
                    Spacer()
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

    private var thermalSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let th = store.localThermal {
                HStack {
                    Label("本机温控 (\(th.host))", systemImage: "thermometer.medium")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.secondary)
                    Spacer()
                    HStack(spacing: 6) {
                        if let cpu = th.cpuMaxC {
                            Text("CPU \(Int(cpu))°C")
                        }
                        if let rpm = th.fanRpm {
                            Text("\(rpm) RPM")
                        }
                    }
                    .font(.caption2.monospacedDigit())
                    .foregroundStyle(.secondary)
                }

                HStack(spacing: 6) {
                    thermalButton("均衡", mode: "server_balanced")
                    thermalButton("重算", mode: "heavy_compute")
                    thermalButton("静音", mode: "meeting_quiet")
                }
            }
        }
    }

    private func thermalButton(_ title: String, mode: String) -> some View {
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
                store.openExternal("https://net.coffee/")
            } label: {
                Label("Net.Coffee", systemImage: "cup.and.saucer")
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
