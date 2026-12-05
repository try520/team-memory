package mcpserver

// toolDefs 返回所有工具的定义（记忆 5 个 + 技能 2 个）。工具不接受 project 参数：项目由端点路径决定。
// 描述面向模型：写清「什么时候调、参数什么语义、返回什么结构、下一步做什么」。
func toolDefs() []any {
	return []any{
		map[string]any{
			"name":  "memory_get_rules",
			"title": "读取项目规则与索引",
			"description": "在任何读取或写入之前先调用。返回服务级规则、项目 RULE.md 索引全文、文件清单、索引体检 warnings、" +
				"TASKS.md 当前占用表 tasks[]（task/status/next/files/owner/updated）、当月/上月 journal 索引、距上次记录的天数（last_write / days_since_write / record_reminder），以及写入所需的 session。" +
				"开工前看 tasks：要改的文件若已出现在别人的行里，先说明再避开或沟通，不必为了看占用再单独 memory_read TASKS.md。" +
				"用返回索引里的「适用场景/举例」决定先读哪些最相关的主题文档，覆盖本次要碰的代码和数据即停，不够再继续；不必一次读完整 topics/ 目录。" +
				"服务端会回显 user_name 与 user_name_source（param / header / session）：姓名通常来自客户端配置的 X-Memory-User 请求头，" +
				"通常无需在工具参数里重复传；仅临时改用别的名字时才传 userName。" +
				"返回 upgrade 字段（来自服务端最新版，非磁盘旧规则）：needed、version、items[]、hint；needed=true 或用户说「升级团队记忆」时用 memory_upgrade 对齐。" +
				"返回结构：{project, rule_hash, session, user_name, user_name_source, service_rule, index, files[], tasks[], journal_index[], warnings[], journal_window, last_write, days_since_write, record_reminder, upgrade}。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"userName": map[string]any{"type": "string",
						"description": "可选。仅临时改用别的名字时传；正常由客户端 X-Memory-User 头统一提供，不要每次重复传"},
				},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":  "memory_read",
			"title": "读取记忆文件",
			"description": "读取项目内一个 md 文件的全文：RULE.md、TASKS.md、topics/**/*.md、journal/**/*.md。" +
				"按相关度读索引选中的主题，够用就停；index 里只有场景，结论/原因/坑/代码位置都在主题文档里。" +
				"传 rev 可读该文件被覆盖前的历史快照；文件超过 32KB 时用 next_offset 作为 offset 续读。" +
				"返回结构：{path, rev?, hash, lines, bytes, truncated, next_offset?, content}。" +
				"路径不存在时返回 isError=true、error=NOT_FOUND，并附 available 文件列表。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":   map[string]any{"type": "string", "description": "项目内相对路径，例如 topics/支付回调.md"},
					"rev":    map[string]any{"type": "string", "description": "历史快照文件名，例如 2026-11-16T10-03-11.000.md；不传读当前版本"},
					"offset": map[string]any{"type": "integer", "minimum": 0, "description": "字节偏移，用于大文件续读，默认 0"},
				},
				"required":             []string{"path"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":  "memory_write",
			"title": "写入项目记忆",
			"description": "写入项目记忆，必须带 memory_get_rules 返回的 session（未读规则会返回 428 READ_RULES_FIRST）。" +
				"何时写：命中服务级规则第 4 条任一条件（定了方案或取舍、踩坑并解决、接口/表/配置/依赖变更、关键结论、任务状态变化、纠正旧结论）就立即写，不要等被问、不要攒着；每次会话收尾都写 journal，无事写「本次无需记录：原因」。" +
				"mode=create 新建文件（已存在返回 409）；append 追加内容（journal、结论、坑，不改旧内容）；" +
				"replace 整篇覆盖，必须带 expectedHash（memory_read 返回的 hash），覆盖前自动留历史快照，hash 不符返回 409 HASH_MISMATCH；" +
				"reindex 只作用于 RULE.md，为 topics/ 下没登记的主题补默认行（行尾 <!-- auto -->），不删任何已有行；" +
				"delete 物理删除 topics/ 下的主题文档：先留 .history 快照再删文件，并同步移除 RULE.md「文档索引」里对应的行（返回 index_row_removed）；" +
				"建议先 memory_read 拿 hash 再作为 expectedHash 传入，防误删；delete 不允许删 RULE.md/TASKS.md/journal/技能，方案与计划用 doc_manage(action=delete)。" +
				"新建 topics/ 下的主题必须同时给 index.scene（什么场景必须读，≤120 字）与 index.examples（2~3 个真实提问），" +
				"否则返回 409 INDEX_ROW_REQUIRED；服务端会把索引行按固定格式插入 RULE.md。写 journal/YYYY-MM/ 下的 .md 时，" +
				"服务端会自动改名为 <姓名>-<标题>-<hhmmss>.md（无名则用会话标签；标题取自你给的文件名，占位名退回正文首行）并向当月 journal 索引追加一行。返回结构：{ok, path, hash, lines, index_updated, warnings?, hint?, next}；" +
				"TASKS.md 是开工前计划 + 文件占用表（六列：任务/状态/下一步/涉及文件/推进者/更新时间）：规划完成后先写计划再改代码，" +
				"改文件前先读 TASKS.md 看有没有别的会话登记同一文件，做完立刻删行；服务端只在 warnings 提示冲突、不阻断，" +
				"这是自报约定而非锁，兜底是按文件串行 + expectedHash。" +
				"userName 可选：调用方自报的开发者姓名，用于 TASKS.md 的「推进者」与 journal 文件名/索引「会话标签」。" +
				"正常由客户端配置的 X-Memory-User 请求头统一提供，通常不需要每次传；仅本次要临时改用别的名字时才传。" +
				"优先级：参数 > 请求头 > 会话标签。它不是身份认证，不能用于追责；不知道不要编。参数非法返回 400，请求头非法会被忽略并回落。" +
				"next 是下一步该做什么的提示（例如「索引行已插入，收尾再写 journal」），按它继续，不要写完就走。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "项目内相对路径：RULE.md、TASKS.md、topics/**.md、journal/YYYY-MM/<标题>.md（服务端会改名为 <姓名>-<标题>-<hhmmss>.md，文件名请写这次做了什么）"},
					"content": map[string]any{"type": "string",
						"description": "写入内容（md）。create/replace 是完整正文，append 是要追加的片段；reindex 时忽略"},
					"mode": map[string]any{"type": "string", "enum": []string{"create", "append", "replace", "reindex", "delete"},
						"description": "写入模式：create 新建 / append 追加 / replace 覆盖（需 expectedHash）/ reindex 补索引（仅 RULE.md）/ delete 删除主题（仅 topics/**.md，可选 expectedHash）"},
					"expectedHash": map[string]any{"type": "string",
						"description": "replace 必填；delete 可选（推荐）。memory_read 返回的 hash，用于并发冲突与误删保护"},
					"session": map[string]any{"type": "string",
						"description": "memory_get_rules 返回的 session；规则变更后旧 session 失效，需重新获取"},
					"userName": map[string]any{"type": "string",
						"description": "可选。仅临时改用别的名字时传；正常由客户端 X-Memory-User 头统一提供。≤32 字，不能含竖线/换行；优先级：参数 > 请求头 > 会话标签。不是身份认证，不用于追责"},
					"index": map[string]any{
						"type":        "object",
						"description": "新建主题时必填：索引行的「适用场景」与「举例」",
						"properties": map[string]any{
							"scene":    map[string]any{"type": "string", "description": "什么情况下必须读这篇（触发条件），≤120 字"},
							"examples": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "2~3 个研发真实会问的中文问题"},
						},
						"required":             []string{"scene", "examples"},
						"additionalProperties": false,
					},
				},
				"required":             []string{"path", "mode", "session"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": false},
		},
		map[string]any{
			"name":  "memory_import",
			"title": "批量导入已有知识",
			"description": "把一个已有项目的历史知识批量导入团队记忆，用于首次接入或迁移；日常零散结论仍用 memory_write。" +
				"用法：先用你自己的文件读取工具读源文档，再分批调用本工具（每批 ≤10 篇或 ≤200KB，避免参数过大），" +
				"files 里放原文，path 写成 topics/<文件名>.md；源项目若已有索引表（如「文档|适用场景|举例」三列表），" +
				"把每行的场景与举例放进 index，质量远好于服务端自动生成。" +
				"先带 dry_run=true 预演，看 created / index_added / warnings，再正式导入。" +
				"mode=merge（默认）跳过已存在文件、可反复执行；replace 覆盖并留 .history 快照。" +
				"rule_md 传整篇 RULE.md，只在 replace 或当前索引为空时写入，不会覆盖后来人工补的索引。" +
				"省略 index 时按 reindex 口径给未登记主题补 <!-- auto --> 行，之后应改成真实触发条件。" +
				"必须带 memory_get_rules 返回的 session（未读规则返回 428 READ_RULES_FIRST）。" +
				"返回结构：{ok, project, dry_run, created, replaced, skipped, rule_written, index_added, files[], warnings?, session?, hint}；" +
				"session 仅在 rule_md 被写入时返回，之后继续写用它，否则沿用原 session。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"session": map[string]any{"type": "string",
						"description": "memory_get_rules 返回的 session"},
					"mode": map[string]any{"type": "string", "enum": []string{"merge", "replace"},
						"description": "merge（默认，跳过已存在文件）| replace（覆盖并留历史快照）"},
					"dry_run": map[string]any{"type": "boolean",
						"description": "true 只校验与试算，不落盘；正式导入前先跑一次"},
					"rule_md": map[string]any{"type": "string",
						"description": "整篇 RULE.md（含 ## 文档索引 表格）；merge 下仅在索引为空时生效"},
					"files": map[string]any{
						"type":        "array",
						"description": "要导入的文件，path 用 topics/<文件名>.md",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"path":    map[string]any{"type": "string", "description": "项目内相对路径，如 topics/01-后端架构.md"},
								"content": map[string]any{"type": "string", "description": "该文件完整原文"},
							},
							"required":             []string{"path", "content"},
							"additionalProperties": false,
						},
					},
					"index": map[string]any{
						"type":        "array",
						"description": "索引行，优先从源项目已有索引表抄；省略则自动生成",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"path":     map[string]any{"type": "string", "description": "对应 files 里的 path"},
								"title":    map[string]any{"type": "string", "description": "索引里的文档名，省略取文件名"},
								"scene":    map[string]any{"type": "string", "description": "什么场景必须读，≤120 字"},
								"examples": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "2~3 个真实提问"},
							},
							"required":             []string{"path", "scene"},
							"additionalProperties": false,
						},
					},
				},
				"required":             []string{"session"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":  "doc_manage",
			"title": "管理方案与计划文档（团队知识库）",
			"description": "管理 docs/ 下的方案、计划与团队知识库文档（add/update/delete/list）。" +
				"自然语言触发：「根据讨论生成 xx 方案 / 把这段计划存进知识库」→ add；「修改 / 更新 xx 方案」→ update；" +
				"「删除 xx 方案」→ delete；「有哪些方案 / 计划」→ list。" +
				"新建必须给 scene（什么场景必须读这份方案）与 examples（2~3 个真实提问），服务端按固定格式登记到 RULE.md 的方案索引；" +
				"update 想同步索引行也带 scene；delete 会同时移除索引行并留 .history 快照。全文用 memory_read(path) 读取。" +
				"必须带 memory_get_rules 返回的 session（未读规则返回 428 READ_RULES_FIRST）。" +
				"返回结构：{ok, action, path?, hash?, lines?, index_updated?, docs?, warnings?, hint?, next?}。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "enum": []string{"add", "update", "delete", "list"},
						"description": "add 新建 / update 改全文 / delete 删除 / list 列出全部文档"},
					"path": map[string]any{"type": "string",
						"description": "项目内相对路径，必须以 docs/ 开头、.md 结尾，如 docs/支付重构方案.md"},
					"content": map[string]any{"type": "string", "description": "文档全文；add 与 update 必填"},
					"title":   map[string]any{"type": "string", "description": "索引里的文档名，省略取正文标题或文件名"},
					"scene":   map[string]any{"type": "string", "description": "什么场景必须读，≤120 字；add 必填"},
					"examples": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
						"description": "2~3 个真实提问；add 必填"},
					"userName": map[string]any{"type": "string", "description": "自报姓名，可选；优先取 X-Memory-User 头，其次此参数，最后会话标签"},
					"session":  map[string]any{"type": "string", "description": "memory_get_rules 返回的 session"},
				},
				"required":             []string{"action", "session"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false},
		},
		map[string]any{
			"name":  "memory_upgrade",
			"title": "升级团队记忆到最新版（对齐功能/规则/目录）",
			"description": "把按旧版本初始化的项目幂等对齐到最新版。触发：" +
				"用户说「升级团队记忆 / 升级记忆 / 对齐规则 / 对齐目录」，或 memory_get_rules 返回的 upgrade.needed=true。" +
				"三步：action=check 看差异清单（不写盘）→ action=dry_run 预演（不写盘）→ action=apply 真正执行。" +
				"升级内容：补齐 docs/ 方案知识库目录、RULE.md 的「方案与计划索引」小节与使用规则条款、TASKS.md 六列表头、" +
				"把 docs/ 下未登记文档回填索引、刷新服务级规则到最新版；所有改写先存 .history 快照，不删除用户数据，可重复执行。" +
				"提示来自服务端最新版代码，即使客户端磁盘里的规则文件是旧的也可直接调用。" +
				"必须带 memory_get_rules 返回的 session（未读规则返回 428 READ_RULES_FIRST）。" +
				"返回结构：{ok, action, version, needed, items[{id,title,needed,detail}], applied[], snapshots[], hint, next}。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "enum": []string{"check", "dry_run", "apply"},
						"description": "check 只看差异 / dry_run 预演不写盘 / apply 真正执行；可传 dry_run=true 等价于 action=dry_run"},
					"dry_run":  map[string]any{"type": "boolean", "description": "可选，等价于 action=dry_run，兼容旧调用习惯"},
					"session":  map[string]any{"type": "string", "description": "memory_get_rules 返回的 session"},
					"userName": map[string]any{"type": "string", "description": "自报姓名，可选；升级不写入任何署名内容，仅为接口一致"},
				},
				"required":             []string{"session"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":  "skill_list",
			"title": "列出技能（全局 + 项目）",
			"description": "列出全局技能与当前项目技能清单，只读。何时调：用户问「有哪些技能 / 有没有 xx 技能」时；" +
				"要把某技能提升为全局技能前先确认它存在；memory_get_rules 的 global_skills 已给出全局清单，" +
				"需要项目技能清单或技能描述细节时用本工具。自然语言触发：「把 xx 技能提升为全局技能」时，" +
				"先用本工具确认项目里有 xx，再调 skill_promote(action=submit)。" +
				"返回结构：{global:[{scope,name,description,status,source_project,path}], project:[...], hint}；" +
				"每项 path 可直接传给 memory_read 读全文。status：全局为 pending/approved，项目为 local。",
			"inputSchema": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":  "skill_promote",
			"title": "提审 / 审批全局技能",
			"description": "把项目技能提升为全局技能。promote 一步到位：把技能写到 projects 平级的 skills/<name>/SKILL.md（status=approved），" +
				"并删除项目内副本（移动，不是复制）；需要别人审批时用两阶段 submit（生成 pending）→ approve（转 approved，同样移除来源项目副本）；" +
				"reject/cancel 删除 pending。自然语言触发：「把 xx 技能提升为全局技能」→ action=promote；" +
				"「提审 xx」→ submit；「通过 xx 技能审批」→ approve；「拒绝 / 撤销 xx 的提审」→ reject / cancel。" +
				"提升前先用 memory_write 写好 skills/<name>/SKILL.md（frontmatter 含 name 与 description）。" +
				"提升后该技能出现在所有项目的 memory_get_rules 全局技能清单里，项目里不再有副本，读全文用 memory_read(path=@global/skills/<name>/SKILL.md)。" +
				"必须带 memory_get_rules 返回的 session；无鉴权，任意调用方都可 approve/reject。返回结构：{ok, action, name, status, path?, hint?, next?}。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "enum": []string{"promote", "submit", "approve", "reject", "cancel"},
						"description": "promote 一步提升 / submit 提审 / approve 通过 / reject 拒绝 / cancel 撤销"},
					"name":    map[string]any{"type": "string", "description": "技能名（小写字母、数字、中划线），如 code-review"},
					"reason":  map[string]any{"type": "string", "description": "submit 时说明为什么提审为全局技能，可选"},
					"session": map[string]any{"type": "string", "description": "memory_get_rules 返回的 session"},
				},
				"required":             []string{"action", "name", "session"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false},
		},
	}
}
