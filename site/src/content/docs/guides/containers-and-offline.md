---
title: Containers, Offline Bundles & Backups
description: Run Maintainer inside hardened Podman/Docker containers, export air-gapped offline kits, and perform paused state backups and restores.
---

## Rootless Podman & Docker isolation

Maintainer supports `bwrap`, rootless `podman`, and `docker` as isolation backends (`workspace.ResolveContainerBinary` automatically skips stale shim wrappers). Both container backends drop Linux capabilities and lock down filesystems when running repository verification:

```sh
docker build -f Containerfile -t maintai:local .
docker run --rm --cap-drop=ALL --security-opt=no-new-privileges --read-only --network=none \
  maintai:local --version --json
```

Verify both `podman` and `docker` end-to-end counterfactual cycles (`TestContainerFullMaintenanceCycleV3AndCLI`):

```sh
go test -tags=integration -count=1 -v -race ./tests/e2e -run '^TestContainerFullMaintenanceCycleV3AndCLI$'
```

## Disconnected offline bundles

Export a self-contained offline kit containing embedded Draft 2020-12 contract schemas, configuration templates, license/notice inventory, and `SHA256SUMS`:

```sh
./bin/maintainer bundle export --out /opt/maintainer-kit
./bin/maintainer bundle verify --from /opt/maintainer-kit
```

## Consistent SQLite backup & paused restore

```sh
./bin/maintainer backup create --out /var/backups/maintainer-snapshot
./bin/maintainer backup restore --from /var/backups/maintainer-snapshot --home /var/lib/maintainer-restored
```

During restore, Maintainer:
1. Verifies SHA-256 digests across the SQLite database and private artifact files.
2. Executes `PRAGMA integrity_check`.
3. Clears stale worker leases and path locks and marks interrupted executions as `lost`.
4. Sets `pausedAll = true` automatically so external writes cannot resume until an operator inspects remote PR/branch state and executes `maintainer resume --all`.
