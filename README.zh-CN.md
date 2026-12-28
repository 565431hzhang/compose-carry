# compose-carry

**迁移 Docker Compose 项目前，找出目标机缺少的宿主机路径、外部卷和网络。**

[English](README.md)

在源机生成一份 `carry.json`，带到目标机核对。报告按服务列出缺失的目录、文件和设备节点、类型不符的路径，以及指定 Docker 环境中缺少的外部卷和网络。数据搬运和内容校验仍交给原有工具。

## 快速上手：一个检查包，两条命令（Linux）

两台机器都安装 [v1.0.0 或更新版](https://github.com/565431hzhang/compose-carry/releases/latest)。**源机**：在可信的 Compose 项目目录运行：

```sh
./compose-carry pack
```

先核对摘要中的文件引用数、未验证项和排除项。只需安全传输 `carry.json`；不要传输渲染后的配置。`pack` 和 `export` 默认在写入成功时返回 `0`，不代表迁移检查通过。已有文件不会被覆盖，重试可指定 `--out another.json`。

**目标机**：把 `carry.json` 放在当前目录，运行：

```sh
./compose-carry check
```

有外部卷或网络时，改用 `./compose-carry check --docker-context default`，把 `default` 换成目标主机的实际 Docker context。不指定时仍会检查路径，但外部资源会标为未验证且返回 `1`。请在 Docker 宿主机对应挂载的 Linux 文件系统命名空间内运行；路径检查不会跟随远程 context。

一次报告同时展示路径和资源，默认只列问题；不必生成目标快照或再运行 compare。`--all` 显示成功项，`--format json` 供脚本使用，`--bundle another.json` 指定输入。新旧位置或名称不同时，沿用原来的 `--path-map` 和 `--resource-map`。

check 只有在至少存在一项范围内依赖且全部通过时返回 `0`；缺口、未验证或无检查项返回 `1`；输入、平台或输出故障返回 `2`。一个空分栏不会使另一个成功分栏失败。`--fail-on-excluded` 仍对路径排除项严格失败，即使资源栏同一外部资源存在也不消除它：存在性并不验证路径范围外的内容。

检查包为严格版本化 JSON，**整个包合计上限16 MiB**，Linux 新文件权限0600。名称/路径仍可能敏感，格式校验不证明真实性或完整性；check 不修改包。JSON 只有一个顶层 exit_code，各分栏保留全量汇总及明确的 only_problems/fail_on_excluded 标志，过滤后的数组不等于完整清单。两个分栏可能重叠，不能简单相加为唯一路径/资源数。

## 常见迁移场景

| 场景 | 命令或选项 |
| --- | --- |
| 多配置文件和 profile | `./compose-carry pack -f compose.yaml -f prod.yaml --profile web --env-file prod.env` |
| 整个项目目录改名 | `./compose-carry check --move /srv/app=/mnt/app` |
| 在传输前离线预览 | `./compose-carry inspect --move /srv/app=/mnt/app` |
| 目标机重新构建 | `./compose-carry pack --include-build` |
| 迁移使用 Compose Watch 的开发环境 | `./compose-carry pack --include-watch` |
| 要求两个环境文件、一个标签文件 | `./compose-carry pack --expect-env-files 2 --expect-label-files 1` |
| 不接受缺口或排除项 | 源端 `pack --strict`；目标端 `check --fail-on-excluded` |

`-f`（或 `--file`）、`--env-file`、`--profile` 可以重复；`-p` 指定项目名，`--project-directory` 指定项目目录。保持与实际部署的环境和选项一致。路径问题在文本和 JSON 结果中有 `hint` 提示；工具不会替你复制、创建或删除依赖。

`pack` 先用私有临时目录中的空文件验证 Compose 是否保留 `env_file`、可选标记、`label_file`、`devices` 和按需启用的 `develop.watch` 路径，再调用 `docker compose config`，在内存中处理 JSON。它不启动服务、不构建镜像、不保存渲染结果。仅在可信项目和 CLI 环境中使用：Compose 会读取配置、变量和引用文件，远程引用可能联网。探测和渲染共用 60 秒时限，单次标准输出上限 16 MiB；原始诊断不会原样打印。

`pack` 和 `export` 支持相同的检查选项。`--expect-env-files`（含可选项）和 `--expect-label-files` 按引用次数严格匹配，可单独指定，包括 `0`。数量不符返回 `2` 且不写包。计数相同不保证路径正确。`--strict` 遇到源端未验证、排除项、未解析的资源名或无检查项时返回 `1` 且不写包。外部卷在路径栏仍属排除项；严格导出不会查询目标 Docker。省略 `--strict` 可导出诊断包。

### 宿主机设备与开发路径（v1.0.0 后新增）

两端请使用同一版新源码构建的程序，并重新导出。v1.0.0 不收集这两类依赖，也无法读取带 `device` 或 `watch` 的新条目。新版仍可读取证据一致的旧检查包和快照。

例如 `devices: ["/dev/video0:/dev/camera:rw"]`，正常运行 `pack` → `check` 即可核对宿主机的 **`/dev/video0`**，不会把容器内的 `/dev/camera` 当作宿主机依赖。`inspect` 可预览设备和目标路径；`--move`、`--path-map` 只调整检查位置，不修改 Compose，也不放宽匹配条件。宿主机路径须为规范的 Linux 绝对路径。`vendor.example/gpu=all` 等 CDI 选择器列为排除项，不保留选择器内容；`deploy` 下的 GPU 预留不当作主机路径。

- `device` 要求单个字符或块设备节点。源端普通文件、目录均为 `source_unverified`，不递归检查设备目录。目标端缺失为 `target_missing`，类型不同为 `type_mismatch`。
- 同类节点的 `device_number`（主设备号:次设备号）不同时，报告 `device_mismatch` 并返回 `1`。例如 `/dev/null`（`1:3`）与 `/dev/zero`（`1:5`）虽都是字符设备，仍不匹配。编号可能因主机不同而变化，也可能被复用，**相同编号不能证明是同一硬件**。扫描只读取元数据，不进行设备读写，不验证驱动、权限或功能。

若使用 `docker compose watch`，为 `pack`、`export` 或 `source` 加 `--include-watch`，可与 `--include-build` 独立使用。逐条核对 `develop.watch[].path` 的文件或目录类型，支持路径映射。请提供渲染后的规范 Linux 绝对路径。不递归扫描、不同步文件，不保存容器目标、过滤规则或执行命令。默认的生产迁移不要求这些开发路径。

### 在目标机重新构建

默认只检查运行所需依赖。为 `pack`、`export` 或 `source` 加 `--include-build`，会额外检查本地 `build.context` 和 `additional_contexts` 目录、相对于上下文的 Dockerfile（默认 `Dockerfile`，内联时不要求文件），以及构建阶段引用的文件型密钥。远程和服务上下文列为排除项，不保存 URL、构建参数或内联正文。不会执行构建、递归检查 `COPY`、解释 `.dockerignore` 或验证远程内容。请提供渲染后的规范 Linux 绝对上下文路径。新依赖类型为 `build_context` 和 `dockerfile`，文件密钥沿用 `secret`。旧版可能拒绝读取，请两端一起升级。v1.0 仍可读旧 v1 检查包及合法的 v1/v2 快照，不能补回以前漏掉的声明。

### 手动导出

原生 Linux CI 使用 Compose 5.8.1 验证服务文件保留。部分旧插件（如 2.38.2）虽接受选项却丢弃声明；`pack` 遇到这种情况会停止，优先升级 Compose。若自行渲染并核对覆盖范围，可运行：

```sh
set -o pipefail  # Bash
docker compose config --no-env-resolution --format json | ./compose-carry export --config -
```

`export` 本身不运行 Docker，不做插件探测。已有文件用 `./compose-carry export --config compose.json`。`export`、`source`、`resource-manifest`、`resources` 都接受 `--config -`，最多 16 MiB。渲染后的 JSON 可能包含密码，切勿分享。检查管道退出码和导出引用数；省略的引用无法从变量值还原。

## 离线预览检查包（可选，所有平台）

传输前可以先用 `inspect` 看看包里有哪些路径和外部资源，或确认改名后会核对哪些位置。它只读取检查包和指定的映射文件，不访问列出的路径，也不连接 Docker。

```sh
./compose-carry inspect
./compose-carry inspect --bundle carry.json --path-map paths.json --resource-map names.json --format json
```

两份映射均可省略，校验规则和 `check` 相同。路径状态为 `source_ok`、`source_unverified`、`optional_absent` 或 `excluded`；外部资源为 `planned` 或 `unresolved_name`。遇到 `source_unverified` 时，先在源机排查路径或配置，再重新导出。`inspect` 能生成预览就返回 `0`，包括存在缺口或空包的情况；输入输出错误返回 `2`。JSON（`compose-carry.inspect` v1）只展示计划和源端证据，目标机结果由 `check` 给出。

## 服务环境文件与标签文件

Compose 通常会把 `env_file` 的值合并进 `environment`，并可能丢掉文件路径。`pack` 自动使用 `--no-env-resolution`，手动渲染时也请加上。渲染后的 JSON 仍应保密：Compose 自身可能读取文件并输出敏感值。`compose-carry` 只扫描路径元数据，不把文件正文、环境变量值或标签值写进检查包。

| 服务声明 | 源机状态 | 目标机要求 |
| --- | --- | --- |
| `env_file`（默认必需）或 `label_file` | 普通文件 | 必须是普通文件 |
| `env_file` 且 `required: false` | 普通文件 | 必须是普通文件 |
| `env_file` 且 `required: false` | 确认缺失（`inspect` 显示 `optional_absent`） | 也须缺失；多出文件或目录时报告 `target_unexpected`，退出码为 `1` |

例如，目标机多出一个 `local.env` 就可能改变服务环境。源机确认缺少这个可选文件时，检查包记录 `expected: "absent"`。符号链接、元数据访问受限或路径未解析都不能证明文件缺失。目标路径不同时可使用 `--path-map`。

`export` 按引用次数统计，不按唯一路径去重。`env_file` 总数包括可选项，其中缺失的数量为 `optional_absent`。只能核对渲染 JSON 保留的声明，不从项目 `.env`、命令行 `--env-file`、内联 `environment` 或 `labels` 推测服务文件。请在两端使用 v0.9 或更新版本并重新导出：旧包仍可读取，但无法恢复遗漏的引用；v0.8 会拒绝新依赖类型。

## 本地目录型命名卷（Linux）

命名卷也可能依赖宿主机目录。以下是 [Docker Compose 的命名绑定挂载写法](https://docs.docker.com/reference/compose-file/volumes/#driver_opts)。`export` 和 `source` 会把 `/srv/app-data` 记录为 `named_bind`，不再忽略这个目录：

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

识别条件：驱动为 `local` 或省略（Docker 默认值），`type` 为 `none`，`o` 按逗号分隔后含完整的 `bind` 或 `rbind`，例如 `bind,ro`。识别后要求渲染 JSON 中的 `device` 为规范 Linux 绝对路径，缺失或非法时导出返回 `2`。此处必须是**目录**，源机为普通文件会得到 `source_unverified`，目标机为普通文件则是 `type_mismatch`。如果目录搬家，请用 `--path-map`，而非 `--resource-map`。

核对对象是配置声明的目录，不是现有 Docker 卷的实际挂载参数或数据内容。请在两端使用 v0.8 或更新版本。旧版会拒绝含 `named_bind` 的检查包和快照。新版仍可读 v1/v2 快照和 v1 检查包。要补查旧包中遗漏的目录，请在源机重新导出。

## 安装发行包

从同一 [Release](https://github.com/565431hzhang/compose-carry/releases/latest) 下载对应平台的包和 `SHA256SUMS`。建议两端都使用 v1.0 或更新版。

| 系统 | 包名后缀 | 支持范围 |
| --- | --- | --- |
| Linux x86-64 | `linux_amd64.tar.gz` | 全部命令 |
| Linux ARM64 | `linux_arm64.tar.gz` | 全部命令；当前源码及安装包已通过原生 ARM64 CI |
| Windows x86-64 | `windows_amd64.zip` | `inspect`、`compare`、`resource-manifest`、`resources` |
| Windows ARM64 | `windows_arm64.zip` | `inspect`、`compare`、`resource-manifest`、`resources` |
| macOS Intel | `darwin_amd64.tar.gz` | `inspect`、`compare`、`resource-manifest`、`resources` |
| macOS Apple Silicon | `darwin_arm64.tar.gz` | `inspect`、`compare`、`resource-manifest`、`resources` |

原生验证核对 GOOS/GOARCH 并执行匹配的安装包，不用模拟器替代。资源查询需要配置好的 Docker CLI/context；桌面平台 CI 使用注入查询测试，不代表已实测 Docker Desktop daemon。

Docker Desktop 通常把 Linux daemon 放在虚拟机中，macOS/Windows 主机路径不能证明 daemon 看见相同文件系统。因此 source、target、export、check 仍仅支持 Linux，须在 daemon 对应的 Linux 文件系统命名空间内运行。

从同一发行版本下载所需压缩包与 `SHA256SUMS`，放到新的空目录。Linux 先校验再解压（将 VERSION、ARCH 换成实际版本、架构）：

```sh
sha256sum --check --ignore-missing SHA256SUMS
mkdir unpacked
tar -xzf compose-carry_VERSION_linux_ARCH.tar.gz -C unpacked
mkdir -p "$HOME/.local/bin"
install -m 0755 unpacked/compose-carry "$HOME/.local/bin/compose-carry"
"$HOME/.local/bin/compose-carry" --version
```

必须看到所下载包的 `OK`；报错或没有检查任何包都不能继续。需要时将 `$HOME/.local/bin` 加入 shell PATH，无需 root。

macOS Intel 选择 amd64，Apple Silicon 选择 arm64。先对照 SHA256SUMS 中完全相同文件名的哈希，一致后才解压：

```sh
shasum -a 256 compose-carry_VERSION_darwin_ARCH.tar.gz
cat SHA256SUMS
mkdir unpacked
tar -xzf compose-carry_VERSION_darwin_ARCH.tar.gz -C unpacked
mkdir -p "$HOME/.local/bin"
install -m 0755 unpacked/compose-carry "$HOME/.local/bin/compose-carry"
"$HOME/.local/bin/compose-carry" --version
```

macOS 包未使用 Developer ID 签名或 Apple 公证；Go 链接器的 ad-hoc 签名不代表发布者身份认证。Windows 包未进行 Authenticode 签名。系统拦截时，应先核实来源，再使用系统正常的单应用安全审核方式或从源码构建，不要全局关闭 Gatekeeper 或杀毒保护。

Windows Intel/AMD 设备选择 amd64，ARM 设备选择 arm64（替换示例中的 amd64）。对照 `SHA256SUMS` 中相同文件名的哈希，完全一致后再解压安装：

```powershell
Get-FileHash .\compose-carry_VERSION_windows_amd64.zip -Algorithm SHA256
Get-Content .\SHA256SUMS
Expand-Archive .\compose-carry_VERSION_windows_amd64.zip -DestinationPath .\unpacked
New-Item -ItemType Directory -Force "$HOME\AppData\Local\Programs\compose-carry"
Copy-Item .\unpacked\compose-carry.exe "$HOME\AppData\Local\Programs\compose-carry\compose-carry.exe"
& "$HOME\AppData\Local\Programs\compose-carry\compose-carry.exe" --version
```

可在 Windows 环境设置中将安装目录加入用户 PATH。`--version` 显示版本与提交号；校验和用于检查下载损坏，不等同于数字签名或发布者身份认证。

升级时关闭程序、保留旧可执行文件备份，校验新包后只替换已安装程序（PowerShell 可能需要 `Copy-Item -Force`）。卸载只删除已安装程序及自己添加的 PATH 项；不会删除快照或配置。

## 构建

需要 Go 1.24 或更新版本，在仓库根目录执行：

```sh
go build -o compose-carry ./cmd/compose-carry
./compose-carry --help
```

其他平台可以交叉编译 Linux 版：

```sh
GOOS=linux GOARCH=amd64 go build -o compose-carry ./cmd/compose-carry
```

ARM64 主机改用 `GOARCH=arm64`。扫描必须直接在 Docker daemon 所在的 Linux 主机及相应文件系统命名空间中执行；不能在普通容器里或仅通过远程 Docker context 的客户端检查。Windows 和 macOS 可离线运行 `inspect`、`compare`，不支持路径扫描。`resources` 需要可用的 Docker CLI/context。

## 高级用法：分步生成路径快照与比较

### 1. 在源机导出配置并生成快照

使用与实际部署一致的 `-f`、环境、项目目录和 profile 参数；不要使用 `--no-path-resolution` 或 `--no-interpolate`。

```sh
umask 077
docker compose config --no-env-resolution --format json > compose.json
./compose-carry source --config compose.json --out source.json
```

**导出的 Compose JSON 可能含密码，留在源机，不要提交或分享。** 程序只从中提取核对必需的元数据，不把环境变量、内联配置或依赖文件内容带入快照。

### 2. 在目标机检查

通过你自己的安全传输方式带上 `source.json` 和匹配架构的程序。先检查快照里的路径；默认检查相同绝对路径，新旧目录不同时可使用下面的显式映射。

```sh
./compose-carry target --manifest source.json --out target.json
```

路径流程不连接 SSH、不复制数据、不创建缺失路径、不部署服务。只写命令明确指定的快照文件；已有输出一律拒绝覆盖。

### 3. 离线比较

将两份快照放在同一台机器：

```sh
./compose-carry compare --source source.json --target target.json
./compose-carry compare --source source.json --target target.json --format json
```

| 状态 | 含义 |
| --- | --- |
| `matched` | 路径类型符合预期（设备节点还须主次设备号一致），或可选环境文件两端均缺失；不验证内容和权限 |
| `target_missing` | 源机存在的路径在目标机缺失 |
| `target_unexpected` | 源机缺失的可选环境文件在目标机对应位置出现文件或目录 |
| `type_mismatch` | 目标路径或其祖先类型不符 |
| `device_mismatch` | 字符或块设备类型相同，但主次设备号不同 |
| `source_unverified` | 源机无法建立有效基准，目标机存在也不能算通过 |
| `target_unverified` | 目标机存在符号链接、权限限制或其他无法确定的情况 |
| `excluded` | 不在本版核对范围，不计为已验证 |

JSON 报告包含核对范围、范围内条目数、排除条目数、退出码以及每项的预期状态和两端观察结果。

## 聚焦问题与排除项策略

```sh
./compose-carry compare --source source.json --target target.json --only-problems
./compose-carry compare --source source.json --target target.json --only-problems --fail-on-excluded --format json
```

报告保留全量 `summary` 的六个基础计数：matched、target_missing、type_mismatch、source_unverified、target_unverified、excluded，零值也保留。源机缺失的可选环境文件在目标机出现时另加 `target_unexpected`。设备号不符时另加 `device_mismatch`。按依赖条目计数，不按唯一路径去重；`checked` 是范围内条目数，不是成功数。

`--only-problems` 只隐藏 matched 行，排除项仍显示；全量汇总、计数和退出判定不受过滤影响。JSON 显式包含 `only_problems`、`fail_on_excluded`，过滤后的空 `results` 是 `[]`，不代表没有执行检查。文本先显示全量汇总，再列条目并说明显示数量。

`compare` 和 `check` 均支持 `--fail-on-excluded`。启用后，只要有**已记录**的路径排除项就返回 `1`，即使范围内路径全部匹配。`compare` 仅读取路径快照。如需同时检查外部卷和网络，请运行 `check` 并指定 Docker context。

JSON 成功写出时，`exit_code` 与进程退出码一致；输出故障仍返回 `2`，部分写出的报告应丢弃。

## 新旧机器目录不同

`inspect`、`check`、`target` 支持重复 `--move /old=/new`。只匹配路径本身或其子项，`/app` 不会误匹配 `/app2`；最长前缀优先，只替换一次。重复源前缀、无匹配前缀以及不同源路径合并到同一目标（含未映射路径）会被拒绝。旧 v2 快照若有此类冲突也拒绝。`--move` 只规划核对位置，不真的搬迁文件。个别例外可用优先级更高的 `--path-map`。

在目标机准备私有 `paths.json`，明确写出源路径和目标路径：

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

`--path-map` 只做**完整路径精确匹配**：映射 `/srv/app` 不会替换 `/srv/app/data`。键必须是清单内的范围内依赖，两侧必须是规范 Linux 绝对路径；重复键、未知源路径、非字符串和非法路径在扫描前拒绝。同一路径的多个引用共享映射，未提供精确映射时应用 `--move`，否则保留原位置；原本非法的源路径继续未验证，不能借映射修复。

文本报告显示 `source_path` 和 `target_path`；JSON 保留 `dependency.path` 作为源路径并新增 `target_path`。源机身份和证据不会改写。工具**不会修改 Compose、搬运文件或确认 Compose 已改用新路径**；请审核映射和报告，匹配仅针对指定路径。

不传映射仍生成 v1 快照；传入映射（包括 `{}`）生成仅用于 target 的 v2 快照，每项必须记录 `target_path`（排除项为空）。未映射的非法路径保留为未验证，不自动规范化。新版能比较原有 v1 快照，v0.1 会拒绝 v2；映射检查和比较都应使用新版程序。映射文件也有敏感路径元数据，受 16 MiB 输入限制。

## 外部 Docker 卷与网络

```sh
./compose-carry resources --config compose.json --docker-context destination --format json
```

必须显式选择已有 Docker context（允许 `default`）。查询子进程会移除 DOCKER_HOST、DOCKER_CONTEXT、DOCKER_TLS、DOCKER_TLS_VERIFY、DOCKER_CERT_PATH 端点覆盖变量，保留 context 存储和凭据，不修改系统环境。这是独立命令：读取已渲染的 Compose JSON 或最小资源清单，通过 Docker CLI 查询该 context 的 daemon，可能访问远程主机；不读取或修改路径快照、不合并报告、不传输配置，也不证明所选 daemon 与路径扫描主机一致。渲染配置仍可能含密码，不要为了该命令随意传输或公开它。

仅检查服务实际引用的 `external: true` 命名卷和网络。顶层 `name` 优先于逻辑键，不添加项目名前缀；按资源种类和名称合并重复引用，保留服务/逻辑键关联。隐式外部 default 网络会纳入，但 `network_mode` 服务不添加默认网络。普通 Compose 管理资源、匿名卷、未引用定义不检查；输入须使用布尔 external 的渲染 JSON，不支持旧式 external 对象。

每个需要的类别只执行一次只读清单查询，只投影卷名及网络名/完整 ID。卷按完整名称匹配；网络支持名称、完整 ID 或唯一 ID 前缀。重名或名称/ID 冲突保守标为 `unverified`，不猜 Docker 解析优先级。含 `$` 或控制字符的名称保留为未验证。

结果为 `present`、`missing`、`unverified`，附汇总与原因码。只有成功解析的清单里没有候选才算缺失；CLI 不存在、查询失败、超时、输出超限或格式错误不能算缺失。每类查询15秒截止、stdout 上限16 MiB、退出后管道等待上限1秒，原始 stderr 不回显；报告只包含被引用资源，不泄露无关清单。

退出码：至少一项且全部存在为 `0`，缺失/未验证/无项为 `1`，参数、输入或报告写入错误为 `2`；无项时不调用 Docker。存在不代表卷内容、驱动、子网、连接性、权限或应用可用。Docker context 及传输助手由用户管理，须可信；该命令不会启动容器或修改 Docker 资源。

### 跨机只携带最小资源清单

在源机离线导出，不连接 Docker：

```sh
./compose-carry resource-manifest --config compose.json --out resources.json
```

通过你自己的安全传输方式只带上 `resources.json`，再核对目标 context：

```sh
./compose-carry resources --manifest resources.json --docker-context destination --format json
```

清单仅保留被引用的外部资源种类、名称以及服务/逻辑键关联，不复制环境变量值、内联秘密、标签、驱动选项或 daemon 信息。名称本身仍可能敏感，传递前请审阅；原始 Compose 导出留在源机。无须安装 Docker 即可导出；即使清单为空，导出成功也返回 `0`，**导出不等于验证**。检查空清单返回 `1`，且不调用 Docker。

`--config` 与 `--manifest` 必须且只能选一个。资源清单为独立的 `compose-carry.resources` v1 格式，不是路径快照；拒绝未知字段/版本、重复键/资源和冲突引用，但这些校验不证明真实性、时效或完整性。输入和生成清单上限16 MiB；输出必须为新文件，Linux 权限0600，不覆盖已有文件。若清单写完后终端摘要写入失败，仍返回 `2`；请先检查已写出的文件，不要直接用同名重试。

### 目标资源改名

准备私有 `names.json`，没有映射的类别可省略：

```json
{
  "volumes": {"old-db-data": "new-db-data"},
  "networks": {"old-edge": "new-edge"}
}
```

```sh
./compose-carry resources --manifest resources.json --resource-map names.json --docker-context destination --format json
```

映射也支持 `--config`。键是对应类别里的完整原资源名，不是 Compose 逻辑键，不做前缀替换；未映射项继续使用原名。未知原名、重复键、空/非字符串名称、未解析变量/控制字符、同类别多对一目标名称（包括和未映射项碰撞）均在 Docker 查询前拒绝。卷和网络属于不同命名空间。网络目标仍支持完整 ID 与唯一 ID 前缀；不同引用实际解析到同一 Docker 对象的情况不算名称冲突，存在性检查也不证明身份等同。

报告保留 `name` 与 `references`，新增 `checked_name` 表示实际核对目标。工具不会重命名或创建资源、不会改写 Compose，也不证明源目标身份、卷内容或网络配置相同。

### 资源查询诊断

查询故障仍为 `unverified`、退出 `1`；JSON 和文本都增加固定 `hint`，不回显原始 stderr、部分 stdout 或异常详情。可根据原因码排查。

| 原因码 | 排查方向 |
| --- | --- |
| `command_not_found` | 安装 Docker CLI，检查 PATH。 |
| `timeout` | 检查选定 context 和 daemon 连通性后重试。 |
| `output_limit` | 清单 stdout 超过16 MiB，在本地检查清单规模。 |
| `command_failed` | 用 Docker CLI 在本地检查 context、访问权限和凭据。 |
| `query_canceled` | 本次已取消，准备好后重试；不是超时。 |
| `io_error` | 检查程序执行权限、进程或管道故障。 |
| `query_failed` | 未分类故障，在本地查看 Docker 诊断。 |
| `invalid_inventory` | 检查 Docker CLI 兼容性及清单投影格式。 |
| `ambiguous_reference` | 使用无歧义的完整 ID/名称，重新导出 Compose JSON。 |
| `unresolved_name` | 解析 Compose 变量并核查资源名称。 |
| `context_required` | 为 `check` 指定 `--docker-context NAME`，以便查询外部资源。 |

`not_found` 仍代表有效清单里没有候选，现在附带核对名称/context 的建议；`found` 不添加提示。`command_failed` 不等于“daemon离线”或“没有权限”，具体原因需要在本地查看 Docker 自身报错。调用方遇到将来新增原因码不能直接当成成功。

## 路径流程核对范围

- 直接绑定挂载（`bind`）：预期文件或目录类型来自源机实际元数据，不靠后缀猜测。
- 服务实际引用、非外部的本地目录型命名卷（`named_bind`）：要求 `device` 指向目录。
- 服务实际引用的文件型 configs/secrets，要求普通文件；不检查未引用定义。
- Compose 保留的服务 `env_file`、`label_file` 声明。源机缺失的可选环境文件在目标机也须缺失。
- 服务声明的 `devices` 设备节点，以及按需包含的 `develop.watch` 本地路径。
- 路径本身及任意祖先含符号链接时均不跟随。除显式声明的设备节点外，其他特殊文件、元数据访问受限、源机必需路径缺失、相对或未解析路径均不能标为通过。
- 快照严格校验版本、字段名、依赖 ID、重复项、状态组合、共享路径的观察结果一致性、完整依赖集合及源机证据；不只比较两份文件的交集。

普通命名卷、匿名卷、外部卷、NFS/CIFS、其他驱动或挂载类型以及非文件型配置和密钥均列为路径排除项。服务引用的外部卷和网络由 `check` 和 `resources` 单独核对。排除项不计为已验证。如需因排除项返回失败，可为 `check` 或 `compare` 指定 `--fail-on-excluded`。

直接绑定挂载、服务文件和文件型配置、密钥使用相对路径、需要规范化的路径或含 `$`、反斜杠的路径时，标为未验证。`named_bind` 的 `device` 出现这些情况时直接拒绝导出。本工具不替代完整 Compose schema 校验，请输入 Compose 导出的有效 JSON，而不是原始 YAML 或手写短语法。

## 路径流程退出码

- `0`：至少有一项范围内依赖，范围内全部检查成功（target/compare 还要求类型匹配）。
- `1`：有缺口、类型不符、未验证项、没有可检查路径，或 compare 指定 `--fail-on-excluded` 时存在已记录排除项。
- `2`：参数、输入、快照无效，平台不支持扫描，或命令级输入输出错误。

扫描返回 `1` 时仍会写出有效快照，用于继续诊断。需要在有缺口时继续生成报告，不要简单用 `&&` 串联整个流程。再次扫描请使用新输出文件名。

## 隐私与限制

- 路径扫描器本身不联网、不递归目录、不读取依赖文件内容、不修改被扫描路径；resources 和显式指定 context 的 check 则查询 Docker。Linux 使用只获取元数据的文件句柄，逐级拒绝符号链接。
- 必须读取用户明确指定的配置和快照输入，单个输入及生成快照上限均为 16 MiB，超大快照在创建输出前拒绝。Linux 输出快照权限为 `0600`；终端输出或重定向报告的权限由 shell 决定。
- 路径、服务名称和引用仍可能敏感，不要公开真实快照；没有通用脱敏和签名功能。
- 快照只是一个时间点的观察，不证明主机身份、时效或真实性。依赖 ID 用于发现不一致，不防范协调篡改；依赖与源证据完全一致的不同主机快照仍可兼容，用户须选对文件。
- 不验证 UID/GID、ACL、SELinux、容器访问权限、挂载标志、文件内容、命名卷内容、网络设置与连通性、镜像、数据库一致性或应用可用性。
- 先检查不可信清单，不要无必要地用 root 扫描，并使用自己控制的输入/输出目录。故障网络文件系统可能令内核操作等待；不承诺扫描超时。

## 测试

```sh
go test ./...
go vet ./...
```

Linux 测试覆盖缺失、类型变化、祖先符号链接、FIFO、非 root 权限错误和实际二进制完整流程。端到端测试通过修改临时路径来模拟两台主机的差异，不会连接真实服务器。可选的真实 Compose 导出兼容测试：

```sh
COMPOSE_CARRY_TEST_COMPOSE=1 go test ./cmd/compose-carry -run TestComposeExport -v
```

该测试只运行 `docker compose config`，不启动容器或拉镜像。原生 Linux CI 在 AMD64、ARM64 上执行 race、Compose 导出、Docker 资源检查和安装包冒烟测试；Windows/macOS 测试覆盖离线预览与比较、管道输入、资源清单导出、注入 Docker 查询和拒绝扫描。

显式在可用于测试的 Docker daemon 上验收资源检查：测试会创建唯一命名的空卷和内部网络，按记录的名称/ID 删除并确认清理，不启动容器。

```sh
COMPOSE_CARRY_TEST_RESOURCES=1 go test ./cmd/compose-carry -run TestDockerResourcesIntegration -v
```

资源集成测试在本地须显式启用，在一次性原生 Linux CI runner 上明确启用；无 daemon 单元测试覆盖查询失败、歧义、输出上限和截止时间。

### 原生架构与迁移 CI

两个源端 job 使用标准 `ubuntu-24.04` 和 `ubuntu-24.04-arm` 并行运行。每个 job 启动独立的源端、目标端特权 DinD 容器；扫描程序在对应文件系统命名空间内以 UID 1000、零有效 capabilities 执行，只有 daemon 设置需要特权。覆盖缺失、类型不符、修复、映射、链接、权限拒绝和两端外部资源差异。不挂宿主 Docker socket，不发布 daemon TCP 端口。

随后两个目标端 job 并行，分别在原生 ARM64 检查 AMD64 实际导出的统一检查包，以及反方向核对。源端用管道导出。目标端覆盖资源缺失、命名卷目录缺失、同名普通文件、服务文件缺失、多出的可选环境文件、修复、未指定 context 和严格排除策略。应用两种映射后，逐项核对 `inspect` 的目标路径及资源名称与 `check` 的实际结果。全程不传输源 Compose 配置，不写目标快照。合成检查包及架构/提交封套合计编码后不超过16 KiB，仅通过 job outputs 传递，输出缺失、架构或提交不匹配直接失败；不用 QEMU 或外部中转。这是容器隔离测试，不等同于两台物理机。同架构测试还要求直接打包与管道结果一致，验证严格拒绝时不写包、构建依赖、整目录改名与缺失 Dockerfile。

所有 job 要求公开仓库，只使用标准 runner；全部测试 job 最长25分钟。桌面平台固定使用标准 windows-2022、windows-11-arm、macos-15-intel、macos-15，并断言原生系统与架构。关闭缓存，不上传 Actions artifacts 或持久构建缓存；安装包只在 runner 临时生成，测试后删除。DinD 容器及匿名卷由 finally 和 always 步骤清理；硬取消后由 GitHub 销毁临时 runner。显式标签发行附件与测试产物分开。免费依赖 GitHub 的公开仓库标准 runner 政策，不代表能控制账号其他工作流或费用。

## 打包与发行审核

在已提交、无未提交改动的仓库根目录执行，Go 和 Git 须在 PATH 中：

```sh
go run ./cmd/package-release --out dist
COMPOSE_CARRY_RELEASE_DIR=../../dist go test ./cmd/package-release -run TestReleaseArtifacts -count=1 -v
```

`dist` 必须不存在。生成六个压缩包与独立的 `SHA256SUMS`，每包仅含程序、许可证和两份 README。版本单源为 `internal/buildinfo/version.go`，传入 `--version vX.Y.Z` 时必须一致。源码构建显示 `commit dev`，发行包嵌入实际提交号。压缩包元数据和顺序固定，但不承诺不同 Go 版本间逐字节可重复。

标签发行工作流只接受与源码版本一致的 `vMAJOR.MINOR.PATCH`，等待 Linux/Windows/macOS 测试通过后创建**草稿**。不会自动推送标签或覆盖已有发行；人工检查说明和附件后再公开。CI 配置为核对包内容、哈希并执行原生 Windows、macOS、Linux 的 amd64/arm64 程序；实际验证以对应工作流结果为准，不重写历史发行说明。

## 后续方向

显式路径映射和外部资源存在性检查已实现；后续按实际搬迁案例增加更丰富的资源元数据，以及边界明确的权限诊断，不扩张成部署平台。

[Troubleshoot](https://github.com/replicatedhq/troubleshoot)、[DCLint](https://github.com/zavoloklom/docker-compose-linter)、[Compose Volume Check](https://github.com/Profen-BLF/compose-volume-check) 已解决相邻问题；本项目聚焦源机依赖与目标机实际路径的核对，不宣称首创或替代这些项目。

MIT 许可证。开发包含 AI 协助，仍需审阅和测试。
