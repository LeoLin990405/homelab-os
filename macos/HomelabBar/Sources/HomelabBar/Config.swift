import Foundation

struct HomelabConfig: Sendable {
    let baseURL: URL
    let token: String
    let localThermalHost: String

    static func load() -> Result<HomelabConfig, ConfigError> {
        let env = ProcessInfo.processInfo.environment
        var values: [String: String] = [:]

        let envFile = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent(".config")
            .appendingPathComponent("homelab-os")
            .appendingPathComponent("mcp.env")

        if let raw = try? String(contentsOf: envFile, encoding: .utf8) {
            for line in raw.components(separatedBy: .newlines) {
                let trimmed = line.trimmingCharacters(in: .whitespacesAndNewlines)
                if trimmed.isEmpty || trimmed.hasPrefix("#") { continue }
                let cleaned = trimmed.hasPrefix("export ") ? String(trimmed.dropFirst(7)) : trimmed
                guard let eq = cleaned.firstIndex(of: "=") else { continue }
                let key = String(cleaned[..<eq]).trimmingCharacters(in: .whitespaces)
                var val = String(cleaned[cleaned.index(after: eq)...]).trimmingCharacters(in: .whitespaces)
                if (val.hasPrefix("\"") && val.hasSuffix("\"")) || (val.hasPrefix("'") && val.hasSuffix("'")) {
                    val = String(val.dropFirst().dropLast())
                }
                if !key.isEmpty {
                    values[key] = val
                }
            }
        }

        let rawURL = env["HOMELAB_BASE_URL"]
            ?? env["HOMELAB_MCP_URL"]
            ?? values["HOMELAB_BASE_URL"]
            ?? values["HOMELAB_MCP_URL"]
            ?? ""
        let token = env["HOMELAB_API_TOKEN"] ?? values["HOMELAB_API_TOKEN"] ?? ""
        let localHost = env["HOMELAB_LOCAL_THERMAL_HOST"] ?? values["HOMELAB_LOCAL_THERMAL_HOST"] ?? "m5"

        var baseStr = rawURL.trimmingCharacters(in: .whitespacesAndNewlines)
        if baseStr.hasSuffix("/mcp") {
            baseStr = String(baseStr.dropLast(4))
        }
        while baseStr.hasSuffix("/") {
            baseStr.removeLast()
        }

        guard !baseStr.isEmpty, let url = URL(string: baseStr), let scheme = url.scheme,
              (scheme == "https" || scheme == "http"), url.host != nil else {
            return .failure(.missingConfig("未找到有效的 HOMELAB_MCP_URL，请检查 ~/.config/homelab-os/mcp.env"))
        }
        guard !token.isEmpty else {
            return .failure(.missingConfig("未找到 HOMELAB_API_TOKEN，请检查 ~/.config/homelab-os/mcp.env"))
        }

        return .success(HomelabConfig(baseURL: url, token: token, localThermalHost: localHost))
    }
}

enum ConfigError: LocalizedError, Sendable {
    case missingConfig(String)

    var errorDescription: String? {
        switch self {
        case .missingConfig(let msg): return msg
        }
    }
}
