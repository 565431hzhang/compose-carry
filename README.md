# compose-carry

**Find missing host paths, external volumes and networks before moving a Docker Compose project.**

[中文说明](README.zh-CN.md)

Export a small `carry.json` on the source host. On the destination, see which service needs each missing directory, file, device node, external volume or network. Check local path metadata and external resource names in the selected Docker context. Keep using your usual tools to move and validate data.

## Quick start: one bundle, two commands (Linux)

Install [v1.0.0 or newer](https://github.com/565431hzhang/compose-carry/releases/latest) on both hosts. **Source host** — run inside a trusted Compose project directory:

```sh
./compose-carry pack
```

Review the file counts, unverified paths and exclusions. Transfer only `carry.json` using a secure channel, never the rendered configuration. By default `pack` and `export` return `0` for a successful write, not a migration verdict. Existing files are never overwritten. Use `--out another.json` to export again.

**Destination host** — put `carry.json` in the current directory and run:

```sh
./compose-carry check
```

For external volumes or networks, use `./compose-carry check --docker-context default` instead, replacing `default` with the correct destination context. Omitting it still checks paths, but leaves external resources unverified and returns `1`. Run in the Linux filesystem namespace containing the actual mounts. Path checks do not follow remote Docker contexts.

One report covers both sections; successful rows are hidden by default. No target snapshot file or separate compare step is needed. Use `--all` for all rows, `--format json` for automation, and `--bundle another.json` for another input. Existing `--path-map` and `--resource-map` files work when destination locations/names differ.

Check returns `0` only with at least one in-scope path/resource and all scoped checks passing; gaps, unverified entries, or nothing to check return `1`; input/platform/output errors return `2`. An empty section does not fail a successful other section. `--fail-on-excluded` also fails on path exclusions, even when an overlapping external resource is present: existence does not validate what was excluded from path checks.

The bundle is a strict versioned JSON file, capped at **16 MiB total**, with private `0600` output on Linux. Names/paths may still be sensitive; validation is not authentication or proof of completeness. `check` never modifies the bundle. JSON has one top-level `exit_code`, full per-section summaries and explicit `only_problems`/`fail_on_excluded` flags; filtered results are arrays, not complete inventories. The two sections may overlap, so do not add their counts as unique dependencies.

## Common migrations

| Scenario | Command or option |
| --- | --- |
| Multiple files and a profile | `./compose-carry pack -f compose.yaml -f prod.yaml --profile web --env-file prod.env` |
| Relocate a project tree | `./compose-carry check --move /srv/app=/mnt/app` |
| Preview before transfer | `./compose-carry inspect --move /srv/app=/mnt/app` |
| Rebuild on the destination | `./compose-carry pack --include-build` |
| Move a development project with Compose Watch | `./compose-carry pack --include-watch` |
| Require two environment files and one label file | `./compose-carry pack --expect-env-files 2 --expect-label-files 1` |
| Reject gaps and exclusions | `pack --strict` on the source; `check --fail-on-excluded` on the destination |

Repeat `-f` (or `--file`), `--env-file` and `--profile` as needed. Use `-p` for the project name and `--project-directory` for its directory. Match deployment settings and environment. Path problems include a `hint` in text and JSON; the tool never creates, copies or removes dependencies for you.

`pack` first probes Compose with empty files in a private temporary directory to verify that `env_file`, optional flags, `label_file`, `devices` and (with `--include-watch`) watch paths survive rendering. It then runs `docker compose config` and processes JSON in memory. It never runs `up`, builds an image or saves the rendered configuration. Trust the project and CLI: Compose can read files, interpolate variables and access remote includes. Both commands share a 60-second deadline with a 16 MiB stdout limit per command. Raw diagnostics are not printed.

`pack` and `export` accept the same checks. `--expect-env-files` (including optional entries) and `--expect-label-files` are independent exact reference counts, including zero. A mismatch returns `2` without writing a bundle. Equal counts do not prove the paths are correct. `--strict` returns `1` without writing on any unverified source path, recorded exclusion, unresolved resource name or empty scope. External volumes still count as path exclusions. Strict export does not query destination Docker. Omit `--strict` to write a diagnostic bundle.

### Host devices and development paths (new since v1.0.0)

Use matching builds from the current source on both hosts and export again. v1.0.0 omits these dependencies and cannot read entries of kind `device` or `watch`. The new reader still accepts consistent older bundles and snapshots.

For `devices: ["/dev/video0:/dev/camera:rw"]`, the normal `pack` → `check` workflow checks **only `/dev/video0`**. `inspect` shows the source node and its planned destination. `--move` and `--path-map` change the checked path, not Compose or the required metadata. Only a canonical absolute Linux host path is accepted. CDI selectors such as `vendor.example/gpu=all` are recorded as exclusions without the selector. GPU reservations under `deploy` are not host paths.

- `device` requires an individual character or block node. A regular file or directory on the source is `source_unverified`; directories of devices are not traversed. A missing destination is `target_missing`; the wrong kind is `type_mismatch`.
- If both nodes have the same kind but different `device_number` (`major:minor`), `device_mismatch` returns `1`. For example, `/dev/null` (`1:3`) and `/dev/zero` (`1:5`) are different character devices. Numbers can change across systems or be reused: a match **does not prove hardware identity**. The scanner reads metadata only, performs no device I/O and does not test drivers, access rules or functionality.

For `docker compose watch`, add `--include-watch` to `pack`, `export` or `source`, independently of `--include-build`. Each `develop.watch[].path` must be a rendered absolute Linux path. Its file/directory type must match after mapping. No recursive scan or sync is performed; container targets, filters and commands are not saved. Production checks ignore these rules by default.

### Rebuilding on the destination

Runtime checks are the default. Add `--include-build` to `pack`, `export` or `source` for local `build.context` and `additional_contexts` directories, the Dockerfile relative to its context (default `Dockerfile`, none for inline definitions), and file-backed build secrets. Remote and service contexts are recorded as exclusions without storing URLs, arguments or inline content. This does not build, recursively check `COPY`, interpret `.dockerignore` or verify remote contents. Supply canonical absolute Linux contexts from rendered JSON. Use v1.0 on both hosts: older versions may reject `build_context` and `dockerfile`; file secrets use `secret`. v1.0 still reads old v1 bundles and valid v1/v2 snapshots but cannot restore previously omitted declarations.

### Manual export

Native Linux CI exercises service file preservation with Compose 5.8.1. Some older plugins (e.g. 2.38.2) accept the option but lose declarations. `pack` refuses such a renderer; prefer upgrading. To review and supply your own rendering:

```sh
set -o pipefail  # Bash
docker compose config --no-env-resolution --format json | ./compose-carry export --config -
```

`export` itself never invokes Docker or probes the plugin. Use `./compose-carry export --config compose.json` for a saved file. `export`, `source`, `resource-manifest` and `resources` all accept `--config -` (16 MiB maximum). Never share rendered JSON; it may contain passwords. Check the pipeline status and exported counts. Omitted paths cannot be inferred from resolved values.

## Preview the bundle offline (optional, all platforms)

Use `inspect` before sharing a bundle or applying a map. It reads only the bundle and supplied map files. It lists saved source observations and the paths and external names that `check` would use, without accessing the listed paths or Docker.

```sh
./compose-carry inspect
./compose-carry inspect --bundle carry.json --path-map paths.json --resource-map names.json --format json
```

The maps are optional and the same validation applies as for `check`. Paths show `source_ok`, `source_unverified`, `optional_absent` or `excluded`. External names show `planned` or `unresolved_name`. Review `source_unverified` on the source host, fix the path or configuration, then export again. `inspect` returns `0` when it renders a valid preview, even with gaps or no entries, and `2` on input/output errors. JSON (`compose-carry.inspect` v1) contains no target observations or migration verdict.

## Service environment and label files

Compose normally merges `env_file` values into `environment` and may discard the paths. `pack` adds `--no-env-resolution` automatically. Include it when rendering manually. Keep rendered JSON private: Compose itself may still read files and include sensitive values. `compose-carry` scans only path metadata and never copies file contents, environment values or labels into the bundle.

| Service declaration | Source | Destination requirement |
| --- | --- | --- |
| `env_file` (required by default) or `label_file` | Regular file | Regular file |
| `env_file` with `required: false` | Regular file | Regular file |
| `env_file` with `required: false` | Confirmed missing (`optional_absent` in `inspect`) | Must also be missing; an extra file or directory is `target_unexpected` (exit `1`) |

For example, an extra `local.env` on the destination can change the service environment. The bundle records `expected: "absent"` when that optional file is missing on the source. A symlink, inaccessible metadata or an unresolved path does not prove absence. Use `--path-map` when the destination path differs.

`export` counts references, not unique paths. `env_file` includes optional entries; `optional_absent` counts the missing ones. Only declarations retained in the rendered JSON can be checked. Project `.env`, CLI `--env-file` and inline `environment`/`labels` are not inferred as service files. Use v0.9+ on both hosts and re-export: older bundles still load but cannot recover omitted references, and v0.8 rejects the new dependency kinds.

## Local named bind mounts (Linux)

A named volume can point to a host directory. For this [Docker Compose pattern](https://docs.docker.com/reference/compose-file/volumes/#driver_opts), `export` and `source` now include `/srv/app-data` as `named_bind` instead of excluding it:

```yaml
services:
  app:
    image: busybox
    volumes: ["data:/data"]
volumes:
  data:
    driver: local
    driver_opts:
      type: none
      o: bind
      device: /srv/app-data
```

The driver must be `local` or omitted (Docker's default), `type` must be `none`, and `o` must include the exact comma-separated token `bind` or `rbind` (e.g. `bind,ro`). A recognized bind requires a canonical absolute Linux `device` in the rendered JSON; a missing or invalid device stops export with `2`. A file at this path is **not** a directory: it gives `source_unverified` on the source or `type_mismatch` on the target. Use `--path-map` for a move, not `--resource-map`.

This checks the declared directory, not an existing Docker volume's live mount options or contents. Use v0.8+ on both hosts. Older readers reject `named_bind` in bundles and snapshots. Existing v1/v2 snapshots and v1 bundles still load. Re-export on the source host to include directories omitted by earlier versions.

## Install a packaged binary

Download the matching package and `SHA256SUMS` from the same [release](https://github.com/565431hzhang/compose-carry/releases/latest). Use v1.0 or newer on both hosts.

| Host | Package suffix | Support |
| --- | --- | --- |
| Linux x86-64 | `linux_amd64.tar.gz` | All commands |
| Linux ARM64 | `linux_arm64.tar.gz` | All commands; current source and packages tested on native ARM64 CI |
| Windows x86-64 | `windows_amd64.zip` | `inspect`, `compare`, `resource-manifest`, `resources` |
| Windows ARM64 | `windows_arm64.zip` | `inspect`, `compare`, `resource-manifest`, `resources` |
| macOS Intel | `darwin_amd64.tar.gz` | `inspect`, `compare`, `resource-manifest`, `resources` |
| macOS Apple Silicon | `darwin_arm64.tar.gz` | `inspect`, `compare`, `resource-manifest`, `resources` |

Native validation checks `GOOS/GOARCH` and executes the corresponding package, not an emulated executable. Docker queries require a configured Docker CLI/context; desktop CI uses injected query tests, not a real Docker Desktop daemon.

Docker Desktop generally runs its Linux daemon in a VM. Paths on macOS or Windows do not prove that the daemon sees the same filesystem. `pack`, `source`, `target`, `export`, and `check` remain Linux-only; run them in the daemon's corresponding Linux filesystem namespace.

Download the package for your host and `SHA256SUMS` from the **same version** into a new empty directory. On Linux, verify the downloaded package before extracting (replace VERSION and ARCH with the selected release and architecture):

```sh
sha256sum --check --ignore-missing SHA256SUMS
mkdir unpacked
tar -xzf compose-carry_VERSION_linux_ARCH.tar.gz -C unpacked
mkdir -p "$HOME/.local/bin"
install -m 0755 unpacked/compose-carry "$HOME/.local/bin/compose-carry"
"$HOME/.local/bin/compose-carry" --version
```

Require an `OK` for the archive you downloaded; do not proceed on an error or if nothing was checked. Add `$HOME/.local/bin` to your shell PATH if needed. No root privileges are required.

On macOS, select `amd64` for Intel or `arm64` for Apple Silicon. Compare the printed hash to the exact filename in `SHA256SUMS` before extraction:

```sh
shasum -a 256 compose-carry_VERSION_darwin_ARCH.tar.gz
cat SHA256SUMS
mkdir unpacked
tar -xzf compose-carry_VERSION_darwin_ARCH.tar.gz -C unpacked
mkdir -p "$HOME/.local/bin"
install -m 0755 unpacked/compose-carry "$HOME/.local/bin/compose-carry"
"$HOME/.local/bin/compose-carry" --version
```

macOS packages are not Developer ID signed or Apple-notarized; a Go linker ad-hoc signature is not publisher authentication. Windows packages are not Authenticode signed. If the OS blocks execution, review its normal per-app security approval after verifying the source, or build from source; do not disable Gatekeeper or antivirus globally.

On Windows, select `amd64` for Intel/AMD or `arm64` for ARM devices (replace amd64 in the example). Compare the hash to the matching filename in `SHA256SUMS` before extraction:

```powershell
Get-FileHash .\compose-carry_VERSION_windows_amd64.zip -Algorithm SHA256
Get-Content .\SHA256SUMS
Expand-Archive .\compose-carry_VERSION_windows_amd64.zip -DestinationPath .\unpacked
New-Item -ItemType Directory -Force "$HOME\AppData\Local\Programs\compose-carry"
Copy-Item .\unpacked\compose-carry.exe "$HOME\AppData\Local\Programs\compose-carry\compose-carry.exe"
& "$HOME\AppData\Local\Programs\compose-carry\compose-carry.exe" --version
```

Add that installation directory to your user PATH using Windows environment settings if desired. Package version and commit are printed by `--version`. Checksums detect corrupted downloads; they are not signatures and do not establish publisher identity.

To upgrade, close the executable, keep a copy of the old binary, verify the new package, and replace only the installed executable (PowerShell may require `Copy-Item -Force`). To uninstall, delete the installed executable and remove any PATH entry you added. Your snapshots and configuration are separate and are not deleted.

## Build

Requires Go 1.24 or later. From the repository root:

```sh
go build -o compose-carry ./cmd/compose-carry
./compose-carry --help
```

For a Linux host from another platform:

```sh
GOOS=linux GOARCH=amd64 go build -o compose-carry ./cmd/compose-carry
```

Use `GOARCH=arm64` for a Linux ARM64 host. Run the scanner directly on the Docker daemon's host, in the filesystem namespace containing its mounts, not in an ordinary container or on a client pointing at a remote daemon. Windows and macOS can run `inspect` and `compare` offline. Host scanning requires Linux. `resources` requires a working Docker CLI/context rather than local Linux path access.

## Advanced: separate path snapshots and comparison

### 1. Source host

Export the effective configuration using the same `-f`, environment, project directory and profile options as your deployment. Do not use `--no-path-resolution` or `--no-interpolate`.

```sh
umask 077
docker compose config --no-env-resolution --format json > compose.json
./compose-carry source --config compose.json --out source.json
```

**The exported Compose JSON may contain secrets.** Keep it on the source host; do not commit or share it. The scanner parses that input but does not copy environment values, inline config contents, or dependency file contents into its snapshot.

### 2. Destination host

Transfer only `source.json` and the appropriate binary using your own secure transport. Inspect the snapshot before scanning: it names paths to check. By default the paths are identical on both hosts. For different destination paths, provide an explicit map as described below.

```sh
./compose-carry target --manifest source.json --out target.json
```

The path workflow performs no SSH, data transfer, directory creation, deployment or application startup. Snapshot output is explicitly created by the command, but existing output files are never overwritten.

### 3. Compare anywhere

Put both snapshots on the same machine:

```sh
./compose-carry compare --source source.json --target target.json
./compose-carry compare --source source.json --target target.json --format json
```

Illustrative result statuses:

```text
target_missing     service="proxy" kind=config source_path="/srv/proxy/config.json" target_path="/etc/proxy/config.json" ...
type_mismatch      service="db" kind=bind source_path="/srv/db/data" target_path="/mnt/db/data" ...
matched            service="worker" kind=secret source_path="/srv/worker/token" target_path="/srv/worker/token" ...
```

`matched` means matching path type (and major:minor for device nodes), or confirmed absence on both hosts for an optional service `env_file`. It does not verify contents or permissions. JSON includes the scope, in-scope/excluded counts, exit code, and each dependency's expectation and both observations.

## Focus on problems and control exclusions

```sh
./compose-carry compare --source source.json --target target.json --only-problems
./compose-carry compare --source source.json --target target.json --only-problems --fail-on-excluded --format json
```

Every comparison includes the established six summary counts (`matched`, `target_missing`, `type_mismatch`, `source_unverified`, `target_unverified`, and `excluded`), including zeros. When an optional env file was absent on the source, `target_unexpected` is added if a destination file appears. `device_mismatch` is included in JSON summaries when nonzero. Counts are per dependency entry, not unique path; `checked` is the number of in-scope entries, not successes.

`--only-problems` hides only matched result rows, retaining exclusions. It never changes the full summary, counts or exit decision. JSON explicitly includes `only_problems` and `fail_on_excluded`; a filtered empty `results` is `[]`, not a claim that nothing was checked. Text shows the full summary before rows and the number shown.

`--fail-on-excluded` returns `1` for any **recorded** path exclusion, even when all in-scope paths match. This option works with `compare` and `check`. `compare` only reads path snapshots. To check external networks and volumes too, run `check` with a Docker context.

For successfully written JSON, `exit_code` equals the process exit code. An output failure returns `2`; any partial report must be discarded.

## Different destination paths

`inspect`, `check` and `target` accept repeated `--move /old=/new` options. A rule matches the path and its descendants, not siblings such as `/app2` for `/app`. The longest matching prefix wins; substitutions never cascade. Duplicate or unmatched prefixes and distinct sources with the same destination (including unmapped paths) are rejected. Older mapped snapshots with conflicting assignments are rejected too. This never moves files. For exceptions, use higher-priority exact overrides with `--path-map`.

Create a private `paths.json` mapping exact source paths to destination paths:

```json
{
  "/srv/app/data": "/mnt/app/data",
  "/srv/app/config.json": "/etc/app/config.json"
}
```

```sh
./compose-carry target --manifest source.json --path-map paths.json --out mapped.json
./compose-carry compare --source source.json --target mapped.json
```

Keys must name in-scope source dependencies; both sides must be canonical absolute Linux paths. Duplicate keys, unknown sources, non-string values and invalid paths are rejected before scanning. `--path-map` uses **exact matching**, not a directory-prefix rewrite: mapping `/srv/app` does not map `/srv/app/data`. Shared references use the same mapping; other paths use `--move` if applicable and otherwise keep their source location. Existing invalid source paths remain unverified and cannot be repaired through a map.

Reports show `source_path` and `target_path` in text; JSON keeps the source in `dependency.path` and adds `target_path`. Source identity and observations are preserved. The tool does **not** change Compose configuration, move files, or verify that Compose uses the mapped paths. Review the map and the report; mapped success is only about those explicitly selected paths.

No map means snapshot format v1. Supplying a map, even `{}`, creates a target-only v2 snapshot with `target_path` on every entry (empty for excluded entries). Unmapped invalid paths are retained as unverified, never silently normalized. This version reads v1 and v2; v0.1 rejects v2. Use the new binary for both mapped scanning and comparison. Mapping files contain sensitive path metadata and share the 16 MiB input limit.

## External Docker volumes and networks

```sh
./compose-carry resources --config compose.json --docker-context destination --format json
```

Use an existing, explicitly selected Docker context (`default` is allowed). Endpoint overrides (`DOCKER_HOST`, `DOCKER_CONTEXT`, `DOCKER_TLS`, `DOCKER_TLS_VERIFY`, `DOCKER_CERT_PATH`) are removed only from the query subprocess environment; context storage and credentials are preserved. This separate command reads rendered Compose JSON or a minimal resource manifest and queries that context's daemon, which may be remote. It does not consume or change path snapshots, merge reports, transfer configuration, or verify that the selected daemon is the host used for path scanning. Keep the rendered input private; do not transfer a secret-containing configuration just to run this command.

Only service-referenced `external: true` volumes and networks are checked. The top-level `name` overrides the logical key without a project prefix. Shared references are grouped by kind/name; the report retains service/key references. Implicit external `default` networks are included unless the service uses `network_mode`. Managed resources, anonymous volumes and unused definitions are ignored. Use rendered JSON with boolean `external`, not legacy object syntax.

The tool requests projected volume names and network names/full IDs using read-only list commands, once per needed category. Volumes match exact names; networks match exact names, full IDs or unique ID prefixes. Duplicate names or name/ID conflicts are conservatively `unverified`, without guessing Docker's resolution priority. Names containing `$` or control characters remain unverified.

Results are `present`, `missing`, or `unverified`, with summary counts and reason codes. Missing means absent from a successfully parsed list. Failed queries, missing Docker CLI, timeouts, oversized output or malformed inventories never mean missing. Each query has a 15-second deadline, a 16 MiB stdout cap and a one-second post-exit pipe wait limit; raw stderr is discarded. Only referenced resources are reported, not unrelated daemon inventory.

Exit codes: `0` requires at least one resource and all present; `1` means missing, unverified or no resources; `2` means input/argument/report-write failure. No resources means no Docker call. Presence does not prove volume contents, driver/subnet compatibility, connectivity, permissions or application readiness. Docker contexts and their transport helpers are user-managed and must be trusted; no containers are started and no Docker resources are modified by this command.

### Carry only the resource manifest

On the source machine, export a minimal manifest without contacting Docker:

```sh
./compose-carry resource-manifest --config compose.json --out resources.json
```

Transfer only `resources.json` using your own secure transport, then check the selected destination context:

```sh
./compose-carry resources --manifest resources.json --docker-context destination --format json
```

The manifest contains only referenced external resource kinds, names, and service/logical-key references. Environment values, inline secrets, labels, driver options and daemon details are not copied. Names can still be sensitive: inspect the file before sharing it. The original Compose export stays private on the source. Export works without Docker installed and returns `0` even for an empty list: **export is not verification**. Checking an empty manifest returns `1` without invoking Docker.

`--config` and `--manifest` are mutually exclusive. Resource manifests use a separate `compose-carry.resources` version 1 format, not path snapshots. Unknown fields/versions, duplicate keys/resources and conflicting references are rejected; this does not prove authenticity, freshness or completeness. Inputs and generated manifests are capped at 16 MiB. Outputs are new files only, mode `0600` on Linux, never overwritten. A failed summary write can return `2` after the manifest was already written; inspect it rather than blindly retrying to the same filename.

### Renamed destination resources

Create a private `names.json`; categories may be omitted:

```json
{
  "volumes": {"old-db-data": "new-db-data"},
  "networks": {"old-edge": "new-edge"}
}
```

```sh
./compose-carry resources --manifest resources.json --resource-map names.json --docker-context destination --format json
```

Maps also work with `--config`. Keys match the complete original name in their category, not a Compose logical key or prefix. Unmapped resources retain their original names. Unknown sources, duplicate keys, empty/non-string names, unresolved variables/control characters and many-to-one target-name collisions (including unmapped resources) fail before any Docker query. Volume and network names are separate namespaces. Network target references still support full IDs and unique ID prefixes; different references resolving to the same Docker object are not detected as name collisions, and presence is not identity verification.

Reports preserve `name` and `references`, adding `checked_name` for the actual query target. No resource is renamed or created, Compose is not rewritten, and source identity, volume content and network equivalence are not verified.

### Resource diagnostics

Failures remain `unverified` with exit `1`; JSON and text include a fixed `hint` without raw stderr, partial stdout or exception details. Use the reason code to decide what to check next.

| Reason | Next step |
| --- | --- |
| `command_not_found` | Install Docker CLI and check PATH. |
| `timeout` | Check selected context/daemon connectivity, then retry. |
| `output_limit` | Inspect the oversized inventory locally; stdout exceeded 16 MiB. |
| `command_failed` | Check context, access and credentials with Docker CLI locally. |
| `query_canceled` | Retry when ready; cancellation is not a timeout. |
| `io_error` | Check executable permissions or process/pipe failures. |
| `query_failed` | Unclassified failure; inspect Docker locally. |
| `invalid_inventory` | Check Docker CLI compatibility and projected list output. |
| `ambiguous_reference` | Use an unambiguous full ID/name and regenerate Compose JSON. |
| `unresolved_name` | Resolve Compose variables and inspect the name. |
| `context_required` | Pass `--docker-context NAME` to `check` to query external resources. |

`not_found` still means missing from a valid inventory and now suggests checking the name/context. `found` has no hint. `command_failed` does not prove the daemon is offline or access is denied: those require examining Docker's own diagnostics locally. Consumers should accept unknown future reason codes instead of treating them as success.

## What the path workflow checks

- Direct bind mounts from rendered Compose JSON; their expected type comes from the source host's metadata, not the path's extension.
- Referenced, non-external local named binds (`named_bind`); the device must be a directory.
- Only service-referenced, file-backed `configs` and `secrets`; these must be regular files.
- Service `env_file` and `label_file` declarations retained by Compose. An optional environment file absent on the source must also be absent on the destination.
- The exact absolute source path, or its explicit mapped destination path. File/ancestor symlinks are not followed; special files other than explicitly declared device nodes, unreadable metadata, missing required paths and non-canonical/unresolved paths remain unverified on the source.
- Service `devices` nodes and opt-in `develop.watch` paths, as described above.
- Snapshot version, exact field names, dependency IDs, duplicate entries, legal states, consistent observations for shared paths, complete dependency sets and preserved source evidence. Mismatched snapshots fail rather than silently comparing their intersection.

The path section excludes ordinary named volumes, anonymous volumes, external volumes, NFS/CIFS and other plugins, other mount types and non-file configs/secrets. Referenced external volumes and networks are checked separately by `check` and `resources`. Exclusions never count as verified. Use `--fail-on-excluded` with `check` or `compare` to fail on recorded exclusions.

Relative paths, paths needing normalization and paths containing `$` or backslashes are unverified for direct binds, service files and file configs/secrets. For `named_bind` these invalid devices stop export. This is not a full Compose schema validator; give it the effective JSON produced by Compose, not raw YAML or hand-authored shorthand.

## Path workflow exit codes

| Code | Meaning |
| --- | --- |
| `0` | At least one in-scope path; all in-scope checks succeeded (and match for target/compare). |
| `1` | A gap, type mismatch, unverified source/target, no in-scope paths, or recorded exclusions with `compare --fail-on-excluded`. |
| `2` | Bad arguments/input/snapshot, unsupported scan platform, or a command-level read/write failure. |

A scan that exits `1` still writes a valid snapshot; use it for diagnosis and comparison. Do not chain all three steps with `&&` if you want a report despite gaps. Use a new output filename for each scan.

## Safety and limits

- The metadata scanner itself makes no network calls, dependency file-content reads, recursive directory walks, or modifications to scanned paths; `resources` and `check` with an explicit context query Docker. Linux scanning uses metadata-only handles and rejects symlinks at every path component.
- Reads of the explicitly supplied Compose JSON and snapshot files are necessary. Inputs and generated snapshots are limited to 16 MiB; an oversized snapshot is rejected before creating an output file. Outputs use mode `0600` on Linux; stdout reports and redirected JSON inherit your shell's permissions.
- Service names, references and absolute paths can still reveal sensitive metadata. Do not publish real snapshots. There is no general-purpose redaction or signing mechanism.
- A snapshot is a point-in-time observation, not proof of identity, freshness or authenticity. IDs detect inconsistent metadata, not maliciously coordinated edits. Two snapshots with identical dependencies and source observations are compatible regardless of which hosts produced them; choose the right files.
- Metadata visibility is not container access. Ownership, UID/GID, ACLs, SELinux, mount flags, file contents, named-volume contents, network settings and connectivity, available images, database consistency and application readiness are **not validated**.
- Inspect untrusted manifests before running them, avoid unnecessary root privileges, and keep inputs/output directories under your control. Paths on unavailable network filesystems can stall kernel filesystem operations; no scan timeout is promised.

## Development

```sh
go test ./...
go vet ./...
```

Linux tests exercise ancestor symlinks, FIFOs, missing/type-mismatched paths, non-root permission denial, and a built-binary source → target → compare flow. The end-to-end test changes temporary fixture paths between snapshots; it does not connect two real servers. Run the optional real Compose-export integration test with:

```sh
COMPOSE_CARRY_TEST_COMPOSE=1 go test ./cmd/compose-carry -run TestComposeExport -v
```

That test invokes `docker compose config`, not `up`, and pulls no images. The native Linux CI jobs run race, Compose export, Docker resource and package smoke tests on both AMD64 and ARM64. Windows and macOS tests cover offline `inspect` and `compare`, piped configuration, resource-manifest export, injected Docker queries and explicit scan rejection.

To explicitly test against a disposable Docker daemon, the integration test creates uniquely named empty volumes and internal networks, removes them by recorded name/ID, and verifies cleanup. It never starts containers:

```sh
COMPOSE_CARRY_TEST_RESOURCES=1 go test ./cmd/compose-carry -run TestDockerResourcesIntegration -v
```

The resource integration test is opt-in locally and explicitly enabled on disposable native Linux CI runners. Unit tests cover failed queries, ambiguity, output limits and deadlines without a daemon.

### Native architecture and migration CI

Two source jobs run concurrently on standard `ubuntu-24.04` and `ubuntu-24.04-arm`. Each runs two independent privileged DinD containers: source and destination. The scanner executes inside the corresponding filesystem namespace as UID 1000 with zero effective capabilities; only daemon setup is privileged. Tests cover missing/type-mismatched paths, repairs, mapping, symlinks, permission denial and independent external resources. No host Docker socket is mounted and no daemon TCP port is published.

Two destination jobs then run concurrently, checking an actual AMD64-generated export bundle on native ARM64 and the reverse. The source pipes the rendered configuration into `export`. The destination tests missing resources, a missing named bind directory, a file in its place, missing service files, an unexpected optional environment file, repairs, context diagnostics and strict exclusions. With both maps applied, the test compares every path and resource name in `inspect` with the actual `check`. It transfers no source configuration and writes no target snapshot. Only a small synthetic bundle, bounded with its envelope to 16 KiB after base64 encoding, crosses jobs through outputs; missing/mismatched outputs fail the test. No QEMU or external relay is used. These are container-isolated environments, not two physical servers. Same-architecture tests also compare direct and streamed bundles, verify rejected exports leave no bundle and exercise a profile, build inputs, a relocated tree and a missing Dockerfile.

All jobs require a public repository and use standard runners. All test jobs stop after 25 minutes. Desktop jobs use standard `windows-2022`, `windows-11-arm`, `macos-15-intel` and `macos-15`, with explicit native OS/architecture assertions. Setup caches are disabled; no Actions artifacts or persistent build caches are uploaded. Packages exist only temporarily on the runner and are removed after tests. DinD containers and their anonymous volumes are removed on normal/failure exits with an always-run fallback; GitHub disposes of the runner after hard cancellation. Explicit tag-triggered Release attachments are separate from test artifacts. Free execution relies on GitHub's public-repository standard-runner policy; these safeguards do not control other account workflows or charges.

## Packaging and release review

From a clean committed checkout, with Go and Git on PATH:

```sh
go run ./cmd/package-release --out dist
COMPOSE_CARRY_RELEASE_DIR=../../dist go test ./cmd/package-release -run TestReleaseArtifacts -count=1 -v
```

`dist` must not exist. The packager produces six archives and a separate `SHA256SUMS`, with only the executable, license and two READMEs in each archive. `internal/buildinfo/version.go` is the single version source; `--version vX.Y.Z` must match it. Source builds show `commit dev`, while packaged binaries embed the actual commit. Archives have fixed metadata/order; byte reproducibility across different Go versions is not promised.

The tag-triggered release workflow accepts only `vMAJOR.MINOR.PATCH` matching the source version, waits for the Linux/Windows/macOS test workflow, and creates a **draft** release. No tag is pushed automatically. An existing release is never overwritten; review notes and assets before manually publishing. CI is configured to check package hashes/contents and execute native Windows, macOS and Linux amd64/arm64 packages. Consult the corresponding workflow result for actual validation; historical release notes are not rewritten.

## Direction

Keep the project focused on host dependency gaps. Potential next increments, guided by actual migration cases: richer external resource metadata and carefully scoped permission diagnostics. No deployment platform or automatic migration is planned.

[Replicated Troubleshoot](https://github.com/replicatedhq/troubleshoot), [DCLint](https://github.com/zavoloklom/docker-compose-linter), and [Compose Volume Check](https://github.com/Profen-BLF/compose-volume-check) solve adjacent problems; this project concentrates on checking the destination host against a source-host path snapshot, rather than replacing those tools. No claim of being the first or only such tool is made.

MIT licensed. Developed with AI assistance; review and testing remain necessary.
