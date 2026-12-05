# 团队研发长久记忆服务（team-memory）

一个进程、一个端口，每个项目一个 MCP 端点，多个大模型共享同一份 md 开发记忆。
无账号、无令牌、无数据库；写入必须来自「已读规则」的会话。

## 快速开始

三步接入：服务端 → MCP → 插件。前两步完成模型即可读写记忆，第三步是给人用的可视化面板。

### 第一步：安装服务端

前置：Docker 与 Docker Compose v2。新建 `docker-compose.yml`（可直接复制仓库里的 [docker-compose.yml](docker-compose.yml)）：

```yaml
services:
  memory:
    image: registry.cn-hangzhou.aliyuncs.com/mybase-tools/develop-memory:0.2.0
    container_name: team-memory
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      DATA_DIR: /data
      PORT: "8080"
      TZ: Asia/Shanghai
    volumes:
      - ./data:/data
```

启动并确认：

```bash
docker compose up -d
curl -s http://127.0.0.1:8080/healthz
# {"ok":true,"pid":1,"projects":0,"sessions":0,"uptime_s":5,"version":"0.2.0"}
```

数据落在同目录 `./data`，备份就是打包它。镜像拉不动、目录权限、单实例限制等细节见[服务端运维](#服务端运维)。

### 第二步：为客户端添加 MCP 服务

每个项目一个地址：`http://<your-server>:8080/mcp/<project>`，最后一段是项目 slug（小写字母、数字、中划线）。
在**项目根目录**建配置文件，强烈建议加 `X-Memory-User` 头自报姓名（用于 TASKS 推进者与 journal 文件名）。

Trae 用 `.trae/mcp.json`：

```json
{
  "mcpServers": {
    "team-memory-<project>": {
      "url": "http://<your-server>:8080/mcp/<project>",
      "headers": { "X-Memory-User": "张三" }
    }
  }
}
```

Claude Code / Qoder / CodeBuddy 用 `.mcp.json`（顶层同为 `mcpServers`，但远程条目要写 `type: "http"`）：

```json
{
  "mcpServers": {
    "team-memory-<project>": {
      "type": "http",
      "url": "http://<your-server>:8080/mcp/<project>",
      "headers": { "X-Memory-User": "张三" }
    }
  }
}
```

两套配置的差异与排错见[接入](#接入)。装好后问一句 **「先读索引，然后告诉我这个项目现在有哪些未完成任务」**，
工具列表出现 `memory_get_rules` / `memory_write` 等工具且能回答，即打通。

### 第三步：配置客户端 rule

服务端不调用大模型，`initialize.instructions` 也不保证被客户端注入。要让模型真的「开场读、结束写」，需要在客户端**每次必注入**的项目说明里写规则。

放哪里：

| 客户端 | 文件 |
|---|---|
| Trae | 项目根 `.trae/rules/project_rules.md`（全局规则 `user_rules.md`） |
| Claude Code | 项目根 `CLAUDE.md` |
| Qwen Code | `QWEN.md` |
| 其他支持 AGENTS.md 的客户端 | `AGENTS.md` |

内容（三行版，直接粘贴）：

```md
## 团队记忆（memory MCP）
- 每次任务开始先调用 `memory_get_rules`，按索引「适用场景」选与本次业务最相关的主题 `memory_read`，覆盖要碰的代码和数据即停，不够再继续。
- 命中服务级规则第 4 条任一条件（定方案/踩坑/接口或表结构变更/关键结论/任务状态/纠正旧结论）立即 `memory_write`。
- 收尾必须写 journal；无事写「本次无需记录：原因」。
```

这是客户端配置，不是服务端能力。服务端只负责门控（未读规则不能写）、索引维护与提醒字段。
完整版（TASKS 占用登记、任务结束强制检查清单、固定收尾格式、错误处理、验收方法）：
[client-rule-prompt.md](../docs/design/client-rule-prompt.md)。原理与实测结论见[让模型真的会写：为什么需要第三步](#让模型真的会写为什么需要第三步)。

关于 TASKS.md：它是开工前的计划 + 文件占用表，固定六列 `任务 | 状态 | 下一步 | 涉及文件 | 推进者（自报） | 更新时间`。
要改 1 个及以上文件时先登记一行再动代码；`get_rules` 返回的 `tasks` 就是当前占用表，目标文件出现在别人行里就先沟通或避开；做完删掉自己那行。

### 第四步：安装 VS Code / Trae 插件

插件是标准 `.vsix`，VS Code 与 Trae 通用，装好后在侧边栏查看和编辑记忆文件，不必全靠对话。

1. 扩展面板 → 右上角 `...` → **Install from VSIX...** → 选 [team-memory-0.2.0.vsix](../vscode-extension/team-memory-0.2.0.vsix)
2. `Ctrl+Shift+P` → `Developer: Reload Window`

命令行安装：

```powershell
code --install-extension .\team-memory-0.2.0.vsix
```

然后在 `settings.json` 填服务地址（**不要带 `/mcp`**）：

```json
{
  "teamMemory.serverUrl": "http://<your-server>:8080",
  "teamMemory.autoConnect": true,
  "teamMemory.requestTimeoutMs": 15000
}
```

项目在侧边栏「切换项目」里选，按工作区记住。树里可浏览主题、方案与计划（`docs/`）、journal、技能，
直接新建或编辑。插件细节见 [vscode-extension/README.md](../vscode-extension/README.md)。

---

## 服务端运维

### 启动

单二进制：

```bash
DATA_DIR=/srv/team-memory PORT=8080 ./team-memory
```

Docker 用上面的 compose 即可。容器以 root 进入口脚本，启动时先把 `DATA_DIR`（默认 `/data`）整个目录 `chown` 给容器内的 `memory`
（uid 10001），再用 `su-exec` 降权运行服务。所以宿主机目录无论是 compose 自动新建的 `root:root`
还是已有数据目录，都不需要手工 `chown`。若挂载点是 NFS 且开了 root_squash（chown 无效），入口脚本
会打印 warn 并继续启动，需要你在挂载侧放行 uid 10001 的写权限。

镜像拉不动时：先看 `docker info` 里的 `Registry Mirrors`，或自行构建时用 build-arg 指定可用的基础镜像：

```bash
docker build --build-arg GO_IMAGE=registry.example.com/library/golang:1.23-alpine \
             --build-arg RUNTIME_IMAGE=registry.example.com/library/alpine:3.20 \
             -t team-memory:0.2.0 .
```

一个数据目录只允许一个实例：启动会在数据目录写 `.pid`，检测到存活进程直接退出。
因此数据目录必须可写：只读挂载会在启动时报「写 PID 文件 … 失败（数据目录需要可写）」；
目录存在但不可写（如 `0555`）会报「初始化数据目录失败: mkdir /data/projects: permission denied」。
备份 = 打包数据目录：`tar czf memory-$(date +%F).tgz -C ./data .`

## 初始化：把已有知识一次性灌进来

新建项目时不用手工拷文件，`POST /import/<project>` 一次收下整批 md：

```json
{
  "mode": "merge",
  "dry_run": false,
  "rule_md": "# xxx 知识索引\n\n## 文档索引\n\n| 文档 | 适用场景 | 举例 |\n| --- | --- | --- |\n",
  "files": [{"path": "topics/01-后端架构.md", "content": "# 后端架构\n..."}],
  "index": [{"path": "topics/01-后端架构.md", "title": "01-后端架构",
             "scene": "涉及后端路由、模块划分的改动前必读", "examples": ["路由怎么定义？"]}]
}
```

- `mode=merge`（默认）跳过已存在文件，可反复执行；`replace` 覆盖并留 `.history` 快照。
- `rule_md` 只在 `replace` 或当前索引为空时写入，避免覆盖后来人工补的索引。
- 省略 `index` 时按 reindex 口径给未登记主题补 `<!-- auto -->` 行；场景取自首段，建议后续改准确。
- `dry_run=true` 只校验与试算（连 `created`/`index_added` 都会预估），不落盘。
- 单次上限 64MB；路径白名单与 `memory_write` 相同（`RULE.md`、`TASKS.md`、`topics/**.md`、`docs/**.md`、`journal/**.md`）。

目录同步用现成 CLI：它遍历目录、映射为 `topics/<相对路径>`，并把旧索引里指向这些文件的链接自动改写到 `topics/`：

```bash
go run ./cmd/import -url http://127.0.0.1:8080 -project my-project \
  -src "/path/to/documents" \
  -rule "/path/to/knowledge-index.md" -dry-run
```

去掉 `-dry-run` 即真正写入；同样的命令再跑一次只输出 `skipped=N`，所以也能用来增量补新文档。

同一个能力也挂在 MCP 上：工具 `memory_import`（需 `session`，走同一套逻辑），让客户端大模型自己读源文档、分批导入。

## 接入

传输统一是 Streamable HTTP，地址 `http://<server>:8080/mcp/<project>`；`Mcp-Session-Id` 由客户端按协议自动携带（服务端在 initialize 响应头签发）。建议在项目级配置里加 `X-Memory-User` 请求头自报姓名，写 TASKS 推进者与 journal 文件名时会用到；不配则回落到 `s_xxxxxxxx` 会话标签。

Trae（`.trae/mcp.json`）、Claude Code（`.mcp.json`）、Qoder（`.mcp.json`）、CodeBuddy（`.mcp.json`）四份可直接复制的项目级配置，见根 README 的 [MCP 接入](../README.md#mcp-接入)。

只支持 stdio 的客户端：`npx -y mcp-remote http://<your-server>:8080/mcp/my-project` 做代理。
首次访问自动创建项目目录、`RULE.md`（含空索引表与使用规则）、`TASKS.md` 和 `docs/`，零注册。
建议首问：**「先读索引，然后告诉我这个项目现在有哪些未完成任务」**——同时验证索引与工具连通。

### 让模型真的会写：为什么需要第三步

实测结论（qwen CLI + deepseek-v4.1-flash / deepseek-v4-pro / glm-5.3-flash，见[方案文档](../docs/design/team-memory-service-plan.md) §5.4）：
服务端 `initialize.instructions` 有的客户端根本不注入上下文；模型也不会因为工具描述就主动
`get_rules`、更不会在任务结束后主动写回。所以第三步那三行必须放进客户端每次必注入的项目说明里，
光靠服务端配置不够。

提示词防不住模型忘记收尾时，可以用 Hook：Trae 的 `.trae/hooks.json` 与 Claude Code 的
`.claude/settings.json` 都支持 `Stop` 事件，在模型准备结束时检查本次会话有没有写 journal，没有就
`{"decision":"block"}` 打回。配置见各自官方文档。

## 八个工具

| 工具 | 用途 |
|---|---|
| `memory_get_rules` | 读服务级规则 + 项目索引（RULE.md 全文），返回 `session`、`user_name`/`user_name_source`（param/header/session）、`tasks`（TASKS.md 当前六列表，用它判断文件占用）、`warnings`、`upgrade`（来自服务端最新版代码，非磁盘旧规则：`needed`/`version`/`items`/`hint`，即使老客户端规则文件过期也能据此发现升级能力）、文件清单、当月/上月 journal 索引、`global_skills` 全局技能清单；可选 `userName` 仅用于临时改名 |
| `memory_read` | 读文件；`rev` 读 `.history` 旧版；超过 32KB 用 `next_offset` 续读；路径含 `skills/<name>/SKILL.md` 与只读的 `@global/skills/<name>/SKILL.md` |
| `memory_write` | `create` / `append` / `replace`（必带 `expectedHash`）/ `reindex`（仅 RULE.md）/ `delete`（仅 `topics/**.md`，物理删除并同步移除索引行，可选 `expectedHash` 防误删）；写技能文件时校验 frontmatter。姓名默认取客户端配置的 `X-Memory-User` 请求头（≤32 字，不能含竖线/换行），可选参数 `userName` 仅用于临时覆盖；优先级：参数 > 请求头 > 会话标签。名字用于 TASKS.md 推进者与 journal 命名；TASKS.md 固定六列，写入时自动升级旧四/五列并在 `warnings` 提示同文件占用（`TASK_CONFLICT`，不阻断） |
| `doc_manage` | `add` / `update` / `delete` / `list` 管理 `docs/` 下的方案、计划与团队知识库文档；`add` 必填 `scene` 与 `examples`（服务端登记到 RULE.md 的「方案与计划索引」），`update` 带 `scene` 同步索引行，`delete` 同时移除索引行并留 `.history` 快照；需 `session`，全文用 `memory_read` 读 |
| `memory_upgrade` | 老版本项目对齐到最新版：`action=check` 看差异 → `dry_run` 预演（不写盘）→ `apply` 执行（幂等、先快照、不删数据）。补齐 `docs/` 目录、RULE.md「方案与计划索引」小节与使用规则条款、TASKS.md 六列表头、未登记文档回填索引、刷新服务级规则；需 `session`。触发词：用户说「升级团队记忆 / 对齐规则 / 对齐目录」，或 `get_rules` 的 `upgrade.needed=true`。提示来自服务端最新版，老客户端磁盘规则过期也可直接调用 |
| `memory_import` | 批量导入已有知识：模型先用自己的文件工具读源文档，再分批调它落盘，需 `session`，先 `dry_run` 预演 |
| `skill_list` | 列出全局技能 + 当前项目技能（只读，无需 session），每项含 `scope/name/description/status/source_project/path` |
| `skill_promote` | 项目技能提升为全局技能：`promote` 一步到位（写到与 `projects/` 平级的 `skills/<name>/SKILL.md`，并删除项目内副本）；需审批时用 `submit`（生成全局 pending）→ `approve`（转 approved，同样移除来源项目副本）/ `reject` / `cancel`，需 `session` |

新建主题必须带 `index: {scene, examples}`，服务端按固定格式把行插进 `RULE.md` 索引表；
写 `journal/YYYY-MM/` 下的 `.md` 时，服务端自动改名为 `journal/YYYY-MM/<姓名>-<标题>-<hhmmss>.md`（姓名取 `X-Memory-User`，
其次是工具参数 `userName`，都没有则会话标签；标题取自你给的文件名，去掉尾部时间，占位名退回正文首行；同名同秒追加 `-2`、`-3` 去重），并向 `journal/YYYY-MM.INDEX.md`
追加一行，「会话标签」列写同一姓名值。

TASKS.md 是开工前的计划 + 文件占用表，六列：`任务 | 状态 | 下一步 | 涉及文件 | 推进者（自报） | 更新时间`。
规划完成后、改代码前先 `memory_write` 写计划（涉及文件用户号或顿号分隔）；改文件前先 `memory_read` 看是否被其他会话登记；
任务完成立刻 `replace` 删行。这是自报的协作约定，不是锁，同时开工仍可能撞上；真正的兜底是按文件串行 + `expectedHash`。

`memory_import` 是给模型用的批量入口：一次可提交多篇原文 + 索引行（`merge` 默认跳过已存在，可反复执行），
适合「这个项目已经有一堆 md 规则，先灌进去」的场景；日常零散结论仍用 `memory_write`。

### 方案与计划（`docs/`）

`docs/` 是团队知识库目录，与 `topics/` 分开：`topics/` 放长期结论，`docs/` 放成篇的方案、计划、评审记录，
两者都进入 RULE.md 的索引供检索。日常用 `doc_manage` 管理，阅读直接用 `memory_read`：

- 「把这个方案存进团队记忆」→ `doc_manage(action=add, path="docs/xxx.md", content=..., scene=..., examples=[...])`
- 「改一下 docs/xxx.md 的结论」→ 先 `memory_read` 拿 `hash`，再 `memory_write(replace)`；索引行变了用 `doc_manage(action=update)` 同步
- 「删掉这个计划」→ `doc_manage(action=delete)`，服务端同时移除索引行并留快照

在 VS Code 插件的「方案与计划」分组里可直接查看和新建。

### 技能（Skill）

技能是可复用的操作手册，数据形态对齐 Agent Skills 的 `SKILL.md`（`---` 包裹的 YAML frontmatter + 正文），
frontmatter 必须有 `name` 与 `description`。项目技能在 `projects/<slug>/skills/<name>/SKILL.md`，
全局技能在 `skills/<name>/SKILL.md`。客户端说自然语言即可，模型按规则映射：

- 「根据之前的操作生成 xx 技能」→ `memory_write` 写 `skills/<name>/SKILL.md`；
- 「修改 / 完善 xx 技能」→ `memory_read` 读全文后 `memory_write` 的 `append` / `replace`；
- 「把 xx 技能提升为全局技能」→ `skill_promote(action=submit)` 提审为 pending，维护者 `approve` 后才进入各项目 `get_rules` 的 `global_skills`。

全局技能对所有项目只读（不能用 `memory_write` 写 `@global/` 路径）；要改全局技能，先在项目里改技能再重新提审。
`submit` → `approve` 为两阶段；服务不内置鉴权与大模型，审批由调用方通过工具完成。

## 旧版本对齐（升级）

按旧版本初始化的项目目录缺少 `docs/`、方案索引与若干规则条款。升级不需要重装或手工迁移数据：
把原有 `./data` 挂给新镜像（0.2.0）启动，由 `memory_upgrade` 幂等对齐。

**老客户端如何知道要升级**：升级提示来自服务端代码常量，每次 `get_rules` 都会返回
`upgrade: {needed, version, items[], hint }`，与磁盘上的旧 `RULE.md` / 旧客户端提示词无关。
因此规则文件过期的老项目，只要照常调一次 `get_rules` 就能发现升级能力。

**触发方式**：用户说「升级团队记忆 / 升级记忆 / 对齐规则 / 对齐目录」，或 `get_rules` 返回
`upgrade.needed=true` 时，调用 `memory_upgrade`。

```text
memory_upgrade(action=check)    → 只读，列出差异清单
memory_upgrade(action=dry_run)  → 预演，不写盘
memory_upgrade(action=apply)    → 真正执行（先快照、幂等、可重复）
```

**对齐项**（逐项检测，见 [upgrade.go](internal/kb/upgrade.go)）：

| id | 补齐内容 |
|---|---|
| `service_rules` | 服务级规则刷新到最新版（含 `doc_manage` / `memory_upgrade` 条款） |
| `rule_doc_index_section` | 项目 RULE.md 补「方案与计划索引」小节 |
| `rule_usage` | RULE.md「使用规则」补 `docs/` 知识库与升级说明 |
| `tasks_header` | TASKS.md 升级为六列表头（推进者（自报）/ 更新时间） |
| `docs_dir` | 创建 `docs/` 方案与计划目录 |
| `doc_index_backfill` | 把 `docs/` 下未登记的文档补进方案索引 |

**安全约束**：必须带 `get_rules` 返回的 `session`（否则 428 `READ_RULES_FIRST`）；
被改写的文件先写入 `.history` 快照（每文件保留最近 50 份）；不删除任何用户数据，旧 TASKS 行原样保留。
升级改写了 `RULE.md`，原 session 的 hash 随之失效，按提示重新 `get_rules` 即可继续写入。

**操作顺序**：`get_rules` 确认 `upgrade.needed=true` → `check` → `dry_run` → `apply` → 再 `get_rules`
复查 `upgrade.needed=false`。

## 协议行为

| 请求 | 响应 |
|---|---|
| POST JSON-RPC（非 initialize）不带 `Mcp-Session-Id` | 400 + JSON-RPC `-32600` |
| `Mcp-Session-Id` 未知 / 过期 / 跨项目 | 404 + `-32001`，客户端重新 initialize |
| 通知（`notifications/initialized` 等） | 202，无 body |
| `Content-Type` 非 `application/json` | 415 |
| `Accept` 只有 `text/event-stream` | 406（本服务只回 JSON） |
| JSON 解析失败 | 400 + `-32700` |
| 不支持的 `MCP-Protocol-Version` | 400 |
| GET（要 SSE 推送） | 405（规范允许） |
| DELETE + 有效 session | 204，会话作废 |

协议错误走 JSON-RPC `error`（-32601 方法不存在、-32602 参数非法、-32001 会话失效），
业务错误走 `result.isError`（428 READ_RULES_FIRST、409 INDEX_ROW_REQUIRED / HASH_MISMATCH、404 NOT_FOUND）。
两套 session：`Mcp-Session-Id` 管传输，`get_rules` 返回的 `session` 管写入门控。

## 三个常见错误

| 错误 | 含义 | 处理 |
|---|---|---|
| `428 READ_RULES_FIRST` / `RULE_CHANGED` | 没读规则，或读完后 `RULE.md` 又变了 | 重新 `memory_get_rules`，把新 `session` 传给 `write` |
| `409 INDEX_ROW_REQUIRED` | 新建主题没给索引行 | 重试时带 `index: {scene:"涉及…的改动前必读", examples:["…？","…？"]}` |
| `409 HASH_MISMATCH` / `EXPECTED_HASH_REQUIRED` | `replace` 没带 hash，或文件已被别人改过 | 重新 `memory_read` 拿最新 `content` 与 `hash`，合并后再 replace |

`get_rules` 的 `warnings` 是索引体检：`missing_in_index`（有文件没登记）、`missing_file`（有行没文件）、
`index_too_large`（>25 行）、`row_too_long`。批量补行用 `memory_write({path:"RULE.md", mode:"reindex"})`，
**reindex 只补不删**；要删主题用 `memory_write(mode=delete)`，服务端会同步移除索引行。

## 验证

```bash
go test ./... -count=1
go run ./cmd/smoke -url http://127.0.0.1:8080 -project demo -n 100
```

冒烟按真实客户端顺序走：initialize（校验 `Mcp-Session-Id`）→ notifications/initialized → tools/list=8 →
get_rules → 缺索引新建 10/10 被拒 → 写主题并读回 → 100 并发 append 无丢失无重复 → reindex 幂等。
