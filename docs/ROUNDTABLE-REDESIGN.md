# 圆桌会议重新设计

状态：M0、M1、M2 主体已落地；M3 已接入模板安装、状态机、席位回滚与灰度；M4 已有动态角色、权重排序和结构化反思，指标已接入基础版。

这份设计把现有的“选几个 Agent，由主持人轮流点名”升级为“角色库 + 编排模板 + 黑板”。目标不变：
接到任务后不写新提示词，只做匹配、注入、调度。

界面原型：[roundtable-redesign.html](roundtable-redesign.html)；宽窗与窄窗截图在
`docs/screenshots/roundtable-redesign.png` 和 `docs/screenshots/roundtable-redesign-narrow.png`。
原型展示目标形态；M0 已在代码中落地稳定的 8 个角色、串行 Playbook 和黑板视图，并行、辩论、规则门和评分审核门也已接入。

## 结论先行

圆桌不是一个更长的聊天框，而是四层：

1. **角色模板**：稳定 ID、显示名、标签、提示词。提示词里没有本次任务。
2. **角色注册中心**：由标签反查角色，主持人只查表，不猜自然语言。
3. **编排模板（Playbook）**：决定用串行、并行还是辩论，谁是收口角色，质量门怎么判。
4. **黑板**：本次任务的输入、发现、冲突、决议和溯源，按阶段裁剪后再注入实例。

五叶现有实现可以复用大部分运行时：`internal/roundtable.Room` 已经有会话、取消、超时、
持久化、群记忆和执行图。缺的是上面四层，不是再造一个 Agent 通信层。

还有一条分层不能混：**角色定义、Agent 绑定、会议实例是三个对象**。角色定义回答“这个视角怎么做”，
Agent 绑定回答“这台机器用哪个程序跑”，实例回答“这场会的第几轮、第几席”。现有代码把三者塞进
`Participant.Provider` 和 `preset:` ID 里，这是后续换模型、换机器会丢身份的根本原因。

## 与现有实现的差距

| 清单要求 | 现状 | 结论 |
| --- | --- | --- |
| 稳定角色 ID | 内置角色用 `preset:explore`，成员 ID 依赖本机预设 | 需要独立的 `role_*_vN`，并保留旧 ID 兼容 |
| 显示名与 ID 分离 | 显示名就是本地化名称 | 需要单独字段，改名不动 ID |
| 能力标签 | `Member.Capabilities` 来自 Agent 配置，仅用于关键词兜底路由 | 标签要成为角色元信息，调度只按标签匹配 |
| 结构化输入/输出契约 | 所有成员共享同一段对话，靠主持人提示词约束 | 每个实例要有独立注入包和输出 schema |
| 串行/并行/辩论 | 只有单线程主持接力，一次一个成员 | 增加编排层；`Room` 继续负责单实例调用 |
| 共享黑板 | 群记忆是“固定笔记 + 最近对话”，不是结构化黑板 | 增加黑板记录，与聊天记录分开 |
| 冲突表示 | 主持人总结时自行处理分歧 | 冲突是黑板记录，带 open/resolved/deferred 状态和双方立场，不能被平均掉 |
| 质量门 | 没有规则校验或审核角色 | M1 增加规则门 + 审核角色双通道 |
| 版本绑定 | 角色提示词可原地改，历史轮次只保存当时文本 | 轮次记录模板 ID 和版本，历史保持可解释 |
| 可观测 | 执行图已有节点、工具、交接 | 增加“命中标签、注入包、质量门判定”三类事件 |
| 角色与 Agent 解耦 | 成员 ID 同时承担角色身份和 Agent 身份 | 成员记录改为 `role_id + binding_id + instance` |
| 上下游契约 | 所有席位共用同一条对话链，靠主持人自然语言转述 | 每个席位独立会话，只接收 `输入契约` 声明的黑板片段 |

## 模块一：命名与身份

### 三层标识

每个角色同时有：

- `id`：机器键，格式 `role_{domain}_{function}_{stance}_v{n}`，只含小写字母、数字和下划线。
- `name`：显示名，格式 `[域]·[职能]·[视角]`，例如 `工程·审阅·挑错`。
- `tags`：封闭枚举标签，用于匹配，不用于展示。

模板正文和元信息分开存放。`name`、`tags` 可以本地化或改词，`id` 和 `vN` 不动。

### 标签字典

先只开四组，全部封闭：

| 组 | 值 | 用途 |
| --- | --- | --- |
| `phase:` | `draft` `analyze` `review` `gate` `close` | 在流程的哪个阶段出场 |
| `cap:` | `diverge` `research` `critique` `verify` `synthesize` `moderate` | 产出什么能力 |
| `mode:` | `serial` `parallel` `debate` | 可参与的通信模式 |
| `stance:` | `neutral` `conservative` `contrarian` `guardrail` | 默认立场强度 |

规则：

- 一个角色最多 6 个标签，必须有且只有一个 `phase:`。
- `cap:` 可以有多个，但调度只用“全部命中”或“任一命中”两种明确规则，不做语义相似度。
- `mode:` 缺省表示三种都可用；`parallel` 要求角色无写文件权限，`debate` 要求有 `stance:`。
- `stance:` 是默认值，实例可以按任务覆写成 `weak` / `medium` / `strong` 的强度。

### 实例名

实例名固定为：

```text
role_engineering_review_contrarian_v1@r2#s1
```

`r{轮次}` 是会议内轮次，`#s{席位}` 是同模板并行时的席位。黑板每条记录都带实例名、轮次和
写入类型，界面可以反查模板、版本和席位。

计划步骤也可以用可选的 `instance` 固定席位名。同一个模板重复出现时，默认依次得到
`#s1`、`#s2`；任务、黑板和计划证据都沿用该名字，重试不会重新编号。

## 模块二：角色模板

### 固定字段

一个角色模板只包含：

```yaml
id: role_engineering_review_contrarian_v1
name: 工程·审阅·挑错
tags: [phase:review, cap:critique, mode:serial, mode:debate, stance:contrarian]
version: 1
status: active
identity: |
  你负责找出方案里最可能让实现返工的问题。
capabilities:
  - 识别边界条件、失败路径和不可逆改动
limits:
  - 不写产品需求，不做最终决议
input:
  expects: [goal, proposal, constraints, evidence]
  max_bytes: 16384
output:
  format: json
  schema:
    findings: [{ claim, evidence, severity, confidence }]
    open_questions: [string]
forbidden:
  - 不臆造未提供的代码或数据
  - 不把“也许”写成结论
stance:
  default: medium
  choices: [weak, medium, strong]
examples:
  - input: ...
    output: ...
```

示例随模板一起保存和导入导出，执行时注入该角色的简报；它不参与标签匹配，也不替代输入/输出契约。

关键约束：模板不写产品名、不写本次目标、不写文件路径、不写“请处理以下任务”。这些都属于注入包。

### 输入/输出契约

输入契约只声明“需要哪几类信息”和上限；内容由编排器从黑板裁剪。

实现上必须给每个席位独立会话。现在的 `priorContextLocked` 会把整段最近对话拼成一条
“Earlier public meeting conversation”发给下一位，等于所有角色共享上下文，既串味也浪费 token。
M0 要改成：席位看不到其他席位的原始对话，只看到黑板里被声明为 `handoff` 的结构化记录。
这不要求现在就重写 `Room` 的调度模型：`Room` 仍可负责“一个席位一次调用”，但调用前由编排层
构造独立的消息列表，而不是复用整场会议的 `recent`。

输出契约要能被下一阶段直接读取：

- `findings`：主张、证据、严重度、置信度。没有证据的主张必须是 `open_questions`。
- `decision`：只允许收口角色输出，包含决定、依据、未决项。
- `conflict`：辩论角色输出分歧时，必须附双方依据，不能只写“有争议”。

自由文本可以作为展示层，但编排和质量门只读结构化字段。

### 禁忌和立场

每个模板必须有一段“不做什么”。没有禁忌段，角色越界时无法判定。

计划步骤可覆写实例级的 `stanceStrength`（`weak` / `medium` / `strong`），运行时写进简报；它只影响措辞和是否主动提出反例，不改变证据标准：

- `weak`：先确认共识，只提一个最关键风险。
- `medium`：默认强度，给出正反两面。
- `strong`：优先攻击假设，必须给替代方案；仍然禁止人身化表达。

## 模块三：角色注册中心

### 注册项

注册项是元信息，不含提示词正文：

```yaml
id: role_engineering_review_contrarian_v1
name: 工程·审阅·挑错
tags: [...]
template: roles/engineering/review_contrarian/v1.md
version: 1
status: active
requires: [goal, proposal]
parallel_safe: true
multi_seat: true
closes_turn: false
```

注册项也不含 Agent ID。Agent 绑定单独存：

```yaml
role_id: role_engineering_review_contrarian_v1
binding: plugin.claude-code
model: ""
prompt_override: ""
```

同一角色可以在不同机器绑定不同 Agent；同一场会议里也可以有同一角色的两个席位。会议只保存
`role_id + binding` 的当时快照，不把绑定写回角色定义。

`status` 只有 `draft` / `active` / `deprecated` / `archived`。`draft` 不出现在新计划候选中，
`deprecated` 不再被新任务拉起，状态只能按 `draft → active → deprecated → archived` 等合法转换前进；
但历史会议仍能按 ID 和版本打开。

### 反向索引

调度器只查两张表：

```text
phase + cap + mode  ->  role IDs
stance              ->  role IDs
```

任务分解输出的是标签，不是角色名。查不到就报“缺少能力”，不进入自然语言猜测。
计划局部角色也随计划保存，因此标签命中的一次性角色在重开会议后仍能被解析。

### 种子角色

M0 先上 8 个，覆盖 `draft -> analyze -> review -> gate -> close`，主持人作为固定规则不占业务角色席位：

| ID | 显示名 | 标签 |
| --- | --- | --- |
| `role_product_draft_neutral_v1` | 产品·起草·中立 | `phase:draft` `cap:diverge` |
| `role_research_analyze_neutral_v1` | 研究·分析·中立 | `phase:analyze` `cap:research` |
| `role_engineering_review_contrarian_v1` | 工程·审阅·挑错 | `phase:review` `cap:critique` |
| `role_qa_verify_conservative_v1` | 质量·验收·保守 | `phase:review` `cap:verify` |
| `role_risk_gate_guardrail_v1` | 风险·把关·底线 | `phase:gate` `cap:verify` |
| `role_writer_close_neutral_v1` | 写作·收口·中立 | `phase:close` `cap:synthesize` |

主持人只做三件事：拆解、调度、汇总。它不产出业务结论；业务结论必须由 `close` 角色或人类发布。

## 模块四：圆桌运行协议

### 默认模式

默认是**串行流水线**，适合有明确上下游的任务，也最容易解释。并行和辩论是按 Playbook 显式开启的，
不是默认行为。

### 三种模式

| 模式 | 谁读黑板 | 谁写黑板 | 谁收口 | 适用 |
| --- | --- | --- | --- | --- |
| 串行 | 当前实例读上游产物和必要约束 | 当前实例写自己的产物 | `close` 角色 | 需求澄清、方案评审、验收 |
| 并行 | 各席位读同一份任务包，互相不可见草稿 | 各席位写独立产物 | 收口前的 `gate`/`review` 复核合并后的黑板 | 多方案对比、分模块排查 |
| 辩论 | 双方读对方上一轮主张和证据 | 双方各写主张、反例和让步 | `close` 角色写决议，保留未决冲突 | 高风险取舍、争议架构 |

并行席位之间不共享临时草稿，避免互相抄结论。辩论必须有轮次上限，默认 2 轮。

### 黑板

黑板不是聊天记录，字段固定：

```text
goal          任务目标和验收标准
inputs        任务包、文件、数据口径
findings      发现，带实例名和证据
conflicts     分歧项、各方依据、状态（open/resolved/deferred）
decisions     决议，带决定人和依据
trace         实例、轮次、标签命中、注入包、质量门
```

每条记录带：

```text
id, kind, instance, template, version, round, seat, time, evidence
```

角色默认只看到裁剪后的黑板，不是全量：

- `draft`：目标和约束。
- `analyze`：目标、约束、上游发现。
- `review`：目标、提案、相关证据和已有冲突；看不到其他审阅者的草稿。
- `gate`：决议草案、未决冲突、证据索引。
- `close`：全量决议相关记录，不含原始工具日志。

实现上，调度器在注册中心构建 `phase + cap + mode` 和 `stance` 两组反向索引；
匹配仍保持封闭枚举，不做自然语言猜测。

### 冲突表示

冲突必须显式记录：

```yaml
id: conflict_...
question: 是否引入本地索引
positions:
  - stance: support
    instance: role_...
    claim: ...
    evidence: ...
  - stance: oppose
    instance: role_...
    claim: ...
    evidence: ...
status: open
```

收口角色可以写 `deferred`，但不能把 `open` 直接改写成“已达成一致”。界面上未决冲突要留在结论旁边。

### 质量门

质量门是**规则门 + 审核角色**双通道，默认“规则门一票否决，审核门按分数阈值”：

| 通道 | 检查 | 失败处理 |
| --- | --- | --- |
| 规则门 | 必填字段、证据引用、冲突状态、输出 schema | 任一不通过，局部重开对应阶段 |
| 审核门 | 审核角色按 0-5 分给完整性、证据、可执行性 | 低于 3 分或任一项为 0，局部重开 |

局部重开只重跑失败的角色或阶段，不整场重来。连续两次失败则暂停，交给人类决定。

### 终止

- 轮次上限由 Playbook 给出：默认串行 3 轮，辩论 2 轮；现有 `MaxHops` 只作为单次调用的安全上限，
  不能再同时充当“整场会议最多几个角色”的业务上限。
- 同一实例连续两次没有新增证据，停止该席位。
- 规则门通过且审核门达标，收口角色出决议后结束。
- 人类随时可以停止并手动发布结论。

## 模块五：实例化与注入

实例化只有三步：

1. 复制模板正文。
2. 注入本次任务包和裁剪后的黑板快照。
3. 挂一个只属于本轮的临时记忆。

没有编译、训练或手写新提示词。

### 注入包

```yaml
goal: ...
phase: review
assignment: ...
inputs: [...]
blackboard_excerpt: [...]
output_override: ...
```

同一模板换注入包就能复用到不同任务。注入包要在执行图里可见，方便复盘“这个角色当时看到了什么”。
节点抽屉把 `goal / phase / assignment / announcement / blackboard_excerpt`
分开显示；渲染后的完整简报仍可按需从侧车读取。

### 临时记忆

临时记忆生命周期等于一场圆桌，结束即丢弃。跨会议只保留黑板里明确写入的 `decisions` 和用户固定的
群记忆，不把每个实例的对话历史带过去。

当前实现把计划步骤和 Playbook 步骤视为无跨轮实例记忆：它们只拿注入包和黑板片段，不读取会议
历史；普通讨论仍使用裁剪后的会议级公开窗口。两者的边界不同，不能把会议窗口当成实例记忆。

## 模块六：可观测与版本

### 轨迹

一次圆桌至少留下：

```text
decomposition  子任务、标签
match          命中的角色 ID 和版本
instance       实例名、席位、注入包摘要
turns          每轮输入输出
gate           规则门和审核门结果
conflicts      未决冲突及最终状态
```

执行图现有节点可以复用；详细视图已增加角色匹配节点和质量门节点。角色匹配节点排在对应执行节点之前，显示封闭标签查询和候选项。

### 版本

角色模板只升版本，不原地覆写。设置中编辑模板会生成新的 `_vN` 定义，旧定义保留；每轮记录模板 ID 和版本，改提示词不影响历史回放。

### 指标

先只记三个能定位到模板的指标：

- 被质量门驳回率。
- 被收口角色改写的比例。
- 越界次数（输出字段不合法、超出禁忌、引用不存在的证据）。

指标只用于定位该改哪个模板，不做角色排名。
当前实现把这三类分别记录为返工、驳回、改决议，以及独立的 `violations` 计数；证据页同时显示驳回率和改写率。

### 迭代闭环

观测 -> 定位模板 -> 只改该模板 -> 升版本 -> 小范围启用。旧版本保留，可回滚。

## 模块七：分期

| 阶段 | 范围 | 完成标志 |
| --- | --- | --- |
| **M0** | 角色 ID/标签、注册中心、8 个种子角色、串行 Playbook、注入包、黑板最小字段 | 已完成：一个任务能自动拉起 2-3 个实例串出可审阅结果 |
| **M1** | 并行、辩论、完整黑板、冲突记录、质量门、上下文裁剪 | 已完成主体：并行只读步骤、辩论、规则门、评分审核门、按声明裁剪的输入与黑板摘要已接入；冲突有 open/resolved/deferred 状态和双方立场，并随会议写入 `blackboard.json` |
| **M2** | 轨迹、版本绑定、单角色指标 | 已完成基础版：任务记录角色版本和注入摘要；计划步骤的每次尝试单独保留输入与检查；证据页与设置页按角色累计执行、返工、驳回和改决议 |
| **M3** | 状态机、灰度启用、回滚 | 已接入模板状态机与版本化编辑、席位试用、按本地项目/用户稳定分组的灰度与失败回退；服务端多租户身份仍需上层提供 |
| **M4** | 动态角色、角色权重、结束后自反思 | 已接入基础版：动态步骤随计划保存、权重限制上下文预算；完成计划的反思与失败重试建议只打开新版本草稿，不自动改写模板 |

## 模块八：本稿的默认决策

清单末尾列的 7 个待决策项，本稿先按以下默认值写死，方便直接评审；要改只需指出哪一条：

1. 命名：“视角型 + 阶段标签”，不用岗位拟人型。
2. 枚举：`phase` 5 个、`cap` 6 个、`mode` 3 个、`stance` 4 个，全部封闭；先不扩。
3. 默认模式：串行；并行和辩论由 Playbook 显式开启。
4. 质量门：规则门一票否决（含未决冲突的双方依据）+ 审核门 3 分阈值。
5. 种子角色：8 个；主持人是调度规则，不占业务角色。
6. 黑板可见性：按 phase 过滤，不整块下发。
7. M4：动态角色、权重、自反思先做可执行的基础版；更复杂的自动优化仍不做。

## 与五叶界面的对应

不新增一套“角色管理”概念，直接复用现有 **设置 → Agent 角色**：

- 角色列表增加 ID、标签和版本，提示词编辑仍在一个地方。
- 角色列表中的每一行同时给出 Agent 和模型；不另设角色矩阵，避免同一绑定出现两次。
- 新建圆桌时，模板选择升级为 Playbook 选择；成员选择仍保留“手动指定”，作为自动编排的覆盖。
- 会议内新增 **黑板** 视图，和 **对话**、**执行 Graph** 并列；窄窗口下黑板内容收进右侧抽屉，
  不挤压对话区。
- 质量门结果出现在收口消息上方，未决冲突保留在结论旁。

## 代码落点

M0 的改动尽量贴着现有边界：

- `internal/roundtable`：新增 `role.go`（模板/标签/注册中心）、`playbook.go`（串行编排）、
  `blackboard.go`（结构化记录与裁剪）。`Group` 增加 `playbook` 和 `blackboard` 字段；旧
  `group.json` 缺这两个字段时按“人工主持、无黑板”读取，不要求迁移。
- `cmd/fiveleaf/agentroundtable.go`：把 `meetingMembers` 的角色解析从 `preset:` 切到稳定角色 ID，
  保留旧 ID 作为兼容别名。
- `cmd/fiveleaf/roundtableroles.go`：注入包从“角色提示词 + 全员名单”改成“模板 + 任务包 + 黑板片段”。
- `cmd/fiveleaf/roundtablelibrary.go`：新建流程增加 Playbook 选择，成员选择作为覆盖。
- `cmd/fiveleaf/roundtableview.go`：增加黑板视图入口，不改变现有对话和执行图。
- `internal/settings`：角色定义增加可选元信息，旧配置继续可读。

## 验收

M0 的最小验收不是“界面好看”，而是：

1. 给一个需求，主持人输出带标签的子任务，注册中心能命中至少两个角色。
2. 两个角色按串行顺序拿到不同的注入包，后者能直接使用前者的结构化输出。
3. 黑板能显示每个结论来自哪个实例、模板版本和轮次。
4. 角色不可用时，会议暂停并说明缺哪个标签，不偷偷换人。
5. 旧会议记录仍能打开，旧 `preset:` 成员仍能继续发言。
6. 关掉并重新打开会议后，黑板、实例名和质量门结果不丢；它们和现有会议记录一起持久化。

### 兼容路径

旧会议不需要迁移成新格式，打开时走只读别名：

```text
preset:explore        -> role_research_analyze_neutral_v1   (display name kept)
preset:plan           -> role_product_draft_neutral_v1      (display name kept)
preset:requirements   -> role_product_draft_neutral_v1      (display name kept)
preset:review         -> role_engineering_review_contrarian_v1 (display name kept)
preset:test           -> role_qa_verify_conservative_v1     (display name kept)
preset:diagnose       -> role_research_analyze_neutral_v1   (display name kept)
preset:moderate       -> 主持人固定规则，不映射到业务角色
```

映射只在读取旧记录时生效，不写回磁盘。新会议一律写稳定角色 ID；旧会议继续人工主持也能工作。
旧记录里的 `preset:moderate` 仍按原样显示为“主持人”，但它不参与标签匹配，也不占用业务角色席位；
新会议的主持人是调度规则，不再是一个可被邀请的 Agent 角色。

现有 `preset:implement`、`preset:document`、`preset:interaction`、`preset:compatibility` 还没有对应种子角色。
M0 先把它们保留为“未分类角色”，不强行归并；否则会把“实现”误当成“起草”，调度结果会和用户预期相反。
