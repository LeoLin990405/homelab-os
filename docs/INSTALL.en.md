# Install

[中文](INSTALL.md) | English

You need Go 1.26, Node.js 26, pnpm and python3 on your computer, and SSH key access to `root` on the gateway.

1. Mount a data disk on the gateway at `/mnt/nvme-docker` and create the directory:

   ```sh
   ssh root@<gateway> mkdir -p /mnt/nvme-docker/apps/hl-home
   ```

2. Describe your network in `site.json`. Start from the [example](../agent/site.example.json) and the [reference](../agent/SITE_CONFIG.md):

   ```sh
   cp agent/site.example.json site.json    # edit it, git ignores this file
   scp -O site.json root@<gateway>:/mnt/nvme-docker/apps/hl-home/
   ssh root@<gateway> chmod 600 /mnt/nvme-docker/apps/hl-home/site.json
   ```

3. Install. The script asks for a console password:

   ```sh
   pnpm install --frozen-lockfile
   ./deploy/deploy-from-mac.sh <gateway> --init
   ```

4. Turn on HTTPS. In `/mnt/nvme-docker/apps/hl-home/deploy` on the gateway, copy `.env.example` to `.env`, fill it in, then run:

   ```sh
   docker compose up -d caddy-tls
   ```

To update, run `./deploy/deploy-from-mac.sh <gateway>`. It tests and builds first, and puts the old version back if the new one fails its checks. To use another directory, set `HL_APP_DIR` and `HL_DATA_MOUNT` on every run.
