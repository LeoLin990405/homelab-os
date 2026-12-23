# 安装

中文 | [English](INSTALL.en.md)

电脑上需要 Go 1.26、Node.js 26、pnpm、python3，并能用 SSH 密钥登录网关的 `root`。

1. 在网关上把数据盘挂载到 `/mnt/nvme-docker`，建好目录：

   ```sh
   ssh root@<网关> mkdir -p /mnt/nvme-docker/apps/hl-home
   ```

2. 在 `site.json` 里描述你的网络，参考[示例](../agent/site.example.json)和[配置说明](../agent/SITE_CONFIG.md)（英文）：

   ```sh
   cp agent/site.example.json site.json    # 改成自己的，git 会忽略它
   scp -O site.json root@<网关>:/mnt/nvme-docker/apps/hl-home/
   ssh root@<网关> chmod 600 /mnt/nvme-docker/apps/hl-home/site.json
   ```

3. 安装，过程中会让你设置管理密码：

   ```sh
   pnpm install --frozen-lockfile
   ./deploy/deploy-from-mac.sh <网关> --init
   ```

4. 开启 HTTPS。在网关的 `/mnt/nvme-docker/apps/hl-home/deploy` 里把 `.env.example` 复制成 `.env`，填好后运行：

   ```sh
   docker compose up -d caddy-tls
   ```

更新时运行 `./deploy/deploy-from-mac.sh <网关>`：先测试和构建，新版本检查不通过就换回旧版本。想装到别的目录，每次运行都要设置 `HL_APP_DIR` 和 `HL_DATA_MOUNT`。
