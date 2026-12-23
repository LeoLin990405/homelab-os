# Security

[中文](#安全说明)

**Reporting**: use the private report on the Security tab of the repository, not a public issue. Include the version, the steps and the impact. Do not attach your `auth.json`, `site.json` or subscription addresses.

**Design**

- The console runs as root and can change the network. Keep it on your LAN or a trusted VPN, never forward it to the internet.
- It listens on `127.0.0.1:4180`. Caddy provides HTTPS. Do not serve it over plain HTTP.
- If `auth.json` is missing or damaged, the console locks. Only an explicit `"enabled": false` turns authentication off.

**Known limits**

- Trusted devices are recognized by MAC address, which others on the same LAN can forge. If that is a concern, do not add trusted devices and use the password only.
- The rescue page on `:4443` is open to every device on the LAN and can lift device restrictions. It is there for when the console cannot be reached.
- Whoever can read the data directory is as powerful as an administrator.

---

# 安全说明

**报告问题**：请用仓库 Security 页的私密报告，不要开公开 issue。附上版本、复现步骤和影响，不要附 `auth.json`、`site.json` 或订阅地址。

**设计前提**

- 控制台以 root 运行，能改动网络。只放在局域网或可信 VPN 里，不要映射到公网。
- 程序只监听 `127.0.0.1:4180`，由 Caddy 提供 HTTPS，不要用明文 HTTP 提供服务。
- `auth.json` 缺失或损坏时锁定，只有明确写入 `"enabled": false` 才关闭鉴权。

**已知限制**

- 可信终端按 MAC 识别，同一局域网内的人可以伪造。不能接受时不要添加可信终端，只用密码。
- `:4443` 救援页面对局域网内所有设备开放，可以解除设备管控，供控制台打不开时自救。
- 能读取数据目录的人等同于管理员。
