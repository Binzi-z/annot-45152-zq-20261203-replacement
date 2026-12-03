# logreview — Windows 离线日志出口契约审查器（Go）

公司把日志出口契约写成**有限的版本化语法**。`logreview` 在完全离线、仅使用 Go 标准库的前提下，
对两套确定性合成配置与声明的合法启用组合做可复算的审查，并证明两版契约在**输出字段来源**与
**保留等级**上等价，或定位**首次分歧的契约条目**与**受影响发布范围**。

- 语言/平台：Go 1.22+（本机用 go1.27 windows/amd64 验证），产物为 Windows `logreview.exe`
- 依赖：**零第三方模块**，`go build ./...` / `go test -count=1 ./...` 全程离线
- 公开合成 schema：[`schema/logreview-case.schema.json`](schema/logreview-case.schema.json)（Draft 2020-12），
  可用 `logreview schema case` 打印
- 冻结的任务种子 [`task/sample.json`](task/sample.json) 被原生兼容（见“种子形状兼容”），且 `task/` 目录未被修改

## 一分钟复算

```powershell
# 在仓库根目录（PowerShell）
go test -count=1 ./...                      # 全部单元/黄金/端到端测试（含黄金字节比对）
go build -o dist/logreview.exe ./cmd/logreview

# 旗舰合规用例：compliant 且 v1/v2 等价
.\dist\logreview.exe check testdata/cases/basic/case.json

# 首次分歧 + 受影响发布范围（退出码 1 = 已证明分歧）
.\dist\logreview.exe equiv testdata/cases/divergence/case.json

# 规模用例：共享证明图 + 删除一项声明后的证明节点变化
.\dist\logreview.exe delta testdata/cases/scale/case.json --target entry:direct-07
```

或直接运行一键验收脚本：

```powershell
powershell -ExecutionPolicy Bypass -File scripts/verify.ps1
```

### 八个确定性用例的预期结论（测试与黄金文件锁定）

| 用例 | 顶层 verdict | CLI 退出码 | 关键结论 |
|---|---|---|---|
| `basic` | `compliant` | 0 | 20/20 检查 hold；v1≡v2（9 条目，经 `summary-v2 replaces summary-v1` 谱系归一）；6 组合 × 8 记录 |
| `divergence` | `compliant`（配置审查） | check=0 / equiv=1 | 首次分歧 `evt-trace`：来源 `log.event_id → log.request_id`；次分歧 `user-tier` 保留 `warm→cold`；受影响发布 `rel-2026-09` |
| `inconsistent-deprecation` | `rule_inconsistent` | 2 | `DEPRECATION_MOVED_EARLIER`：共享 `common-base` 废止日 2028-01-01 被 v2 提前到 2027-01-01 |
| `inconsistent-combo` | `rule_inconsistent` | 2 | `UNKNOWN_FLAG_IN_COMBO`、`DUPLICATE_COMBO`、`UNKNOWN_FLAG_IN_CONDITION` |
| `violation` | `non_compliant` | 1 | `crit.token` 6 个反例（4 个守卫关闭 + 2 个路径缺失）；`pii.ssn` archive 超过 cap cold（rank 4>3） |
| `missing-evidence` | `missing_evidence` | 3 | 无映射的 `legacy.note`（`mapping_missing`）与仅外部 feed 的 `ext.rating`（`external_evidence_unavailable`） |
| `tiny-all` | `compliant` | 0 | `all_combinations` 独立展开 2²=4 组合 |
| `scale` | `compliant` | 0 | 16 组合 × 24 记录 × 28 声明；自动选用共享图（15,194 节点） |

退出码约定：`0` 可证合规 / 等价；`1` 存在可证违规或契约分歧；`2` 输入规则不一致或用法/加载错误；
`3` 实际缺证。

## 三类结论如何区分

审查器把每个义务（claim）的判定分为三种证据状态，顶层 verdict 按
`rule_inconsistent > non_compliant > missing_evidence > compliant` 聚合：

1. **输入规则不一致 `rule_inconsistent`**：声明本身自相矛盾或不可赋义——未知 flag、
   重复组合/条目、非法保留层/日期、悬空 `use_def`/`replaces`/alteration、发布绑定不存在、
   受保护字段缺 cap/tier、**共享定义废止时点被提前**等。此时不产出合规结论，只返回稳定错误码列表。
2. **可证合规 `compliant`（含 `hold` 节点）**：在有限闭世界内，对每个合法组合 × 每套配置的每条记录，
   必保留字段都由映射/缺省/合并给出存在证据；受保护字段的实际保留等级 ≤ 指定层。报告附带
   评估计数与（共享模式下）证明图节点/指纹。
3. **实际缺证 `missing_evidence`（`unknown` 节点）**：规则良构但离线证据不足以证明——
   必保留字段**没有任何映射规则**（`mapping_missing`），或其唯一来源是离线包中不存在的外部
   feed（`external_evidence_unavailable`）。这不是违规：不能把“没有映射声明”当作“数据缺失反例”。

另外，当映射规则明确但在某些合法组合/记录下确实缺失时，给出**可证违规 `non_compliant`**，
并附确定排序、可复算的反例（组合键、配置集、记录 id、原因）。这是“验证必须成立”的负面证明，
与“缺证”严格区分。

## 契约语法（`logreview.case/v1`）

根文档关键字段（完整约束见 JSON Schema）：

- `flags`：有限启用标志表；`allowed`：声明的合法组合（省略的 flag 归一为 `false`，重复归一组合报错）；
  或 `all_combinations: true`（≤12 个 flag，确定性二进制枚举）。
- `config_sets`：**两套**（或多套）确定性合成配置集，每集含若干 JSON 记录；记录可用 `id` 或序号稳定命名。
- `contracts`：版本化契约，键为稳定版本键（`v1`/`v2`），含 `version`、`released_at`、
  `entries[]` 与 `def_lifecycle`（版本作用域的共享定义废止日）。
- `defs`：可被多版本共享的中间定义；`Entry.use_def` 引用之，`output` 作为对象根，
  定义内 `fields[]` 展开为叶子声明；`Def.replaces` 与顶层 `alterations[]` 表达定义换代。
- `releases[]`：发布 id → 契约键的绑定，用于分歧的受影响发布范围。

映射能力均有独立单测覆盖（`internal/mapping`）：

- **重命名**：`sources[].path`（如 `log.event_id`）→ 任意 `output`（如 `trace.eventId`），来源路径与输出名解耦。
- **带缺省字段的嵌套对象**：点分 `output` 自动表达嵌套（`user.tier`）；源路径缺失时用
  `default`（任意 JSON，含 `0`/`""`/`null` 语义）补齐；缺省只在无具体来源产出时生效，源存在则源胜出。
- **条件投影**：`when` 支持 `all/any/not`，原子可按 flag（`true/false/eq/ne`）或记录路径
  （`exists/missing/eq/ne`）判定；守卫关闭时该投影不产出——对 `required` 字段即构成跨组合持续性反例。
- **声明式合并**：一个叶子可有多个对象来源，`merge: deep`（默认，递归合并、后者覆盖、不改输入）、
  `replace`（末片段整体替换）、`first`（首个存在片段胜出）；定义级 `merge` 会继承到字段。
- **保留层格**：`ephemeral(0) < hot(1) < warm(2) < cold(3) < archive(4)`；
  受保护字段的有效上限 = `min(声明 max_retention, 各来源 retention 分类)`（最严层），
  合规条件 `rank(retention) <= rank(effective_cap)`。

### 种子形状兼容

`task/sample.json` 没有 `schema` 且含 `contract` 对象时，加载器自动走种子适配器：
`contract.required` → 必保留条目（无映射 → `missing_evidence`）；`contract.retention`
→ 字段保留层；`flags`/`allowed` 直接复用；`alteration{definition,replaces}` → 两个共享定义与换代关系。
因此对冻结种子运行 `check` 得到确定结论 `missing_evidence`（退出码 3），证明工具不会在证据不足时谎报合规。

## 两版契约等价证明

`review.CompareVersions` 按 `contract_order` 取前两个版本，将条目展开为叶子签名
（输出路径、**规范化来源步骤**、`retention`、`max_retention`、required/protected、default、条件哈希）：

- 来源规范化会沿 `Def.replaces`/alteration 计算**谱系根**：`summary-v2 replaces summary-v1`
  且内部映射一致时，二者来源签名相等——重命名/换代本身不构成来源分歧。
- 按 A 版条目声明顺序逐项比对，返回**首个**不一致条目（`ordinal/entry_id/kind/component/before/after/detail`），
  并给出全部分歧计数与 `signature_hash`（确定性 SHA-256）。
- `release_scope` 汇总绑定到 A/B 契约的发布；`affected_release_ids` 为 B 侧（新行为）发布，
  并生成确定性摘要字符串。例如 `divergence` 用例首分歧为条目 `evt-trace`（ordinal 1，provenance），
  受影响范围 `[rel-2026-09]`，A 侧 `rel-2026-01` 仍停留在 v1。
- **废止时点单调性**在 `Validate` 中强制：按契约发布时间（缺失则按声明顺序）排列同一 `def_lifecycle`
  日期，后版本日期不得早于前版本；`basic` 中 `common-base` 由 2027-06-01 移到 2028-06-01（允许），
  `inconsistent-deprecation` 反向移动即报错。

## 组合展开与共享表示

- **小用例独立展开全部合法组合**：`runBrute` 以“组合外层 × 记录 × 声明”的独立循环求值，
  每个组合产出 `ComboExpansion{combo_key, evaluations, steps}`，不共享任何求值状态。
  自动模式在概念评估数 `claims × combos × records ≤ 6000` 时选用 brute（`basic`=1152、`tiny-all`=24）。
- **规模输入重用共享表示**：`runShared` 构建内容寻址的 `proof.Graph`，节点键包括
  `cond:<谓词哈希>:<组合键>:<记录>`、`path:<集>/<记录>:<路径>`、
  `defeval:<定义>:<字段序>:<组合>:<记录>`（多个条目引用同一共享定义字段时复用同一节点）、
  `claim:...`、`check:<id>`、`rollup:contract:*`、`rollup:case`、`equiv:<条目>`。
  每节点带确定性结果指纹（结论 JSON 的 SHA-256 前 16 位）与 memo 命中计数。
- 两种模式对同一用例的全部 check 状态必须一致——每个报告的 `proof.crosscheck` 与
  `TestBruteAndSharedAgreeOnAllValidCases` 双重保证。

### 删去一项声明后实际改变的证明节点

`delta <case> --target entry:<id>`（或 `entry:<contract-key>:<id>`、`combo:<canonical-key>`）
在**深拷贝**用例上删除一项声明，分别构建基线/变更后的共享图并做快照 diff：

- `fingerprint_changed`：同键但结论指纹变化的节点；
- `removed_nodes` / `added_nodes`：因声明删除而消失/新出现的节点；
- `changed_proof_nodes = fingerprint_changed + removed + added`（即“实际改变的证明节点”总数）。

`scale` 用例删除 `entry:direct-07`（1 个直接叶子声明）的**锁定可复算结果**
（`TestScaleDeltaMetric` 与 `testdata/cases/scale/delta.golden.json`）：

```
baseline_nodes=15194  mutated_nodes=14785
fingerprint_changed=2   (rollup:contract:v1, rollup:case 的汇总指纹)
removed_nodes=409       (384 个 claim 节点 = 1 claim × 16 组合 × 24 记录
                         + 24 个该条目独占的 path 节点 + 1 个 check 节点)
added_nodes=0
changed_proof_nodes=411
```

基线 15,194 个节点可独立核对：10,752 claim + 1,152 condition + 576 path + 2,688 defeval
+ 24 check + 2 rollup。被多个声明共享的 `cond:always:*` 等节点在删除后保持不变，
  这正是“重用共享表示”的量化证据；diff 明细列表超过 200 条时截断但计数始终完整
（`detail_truncated`）。

## 确定性与可复算

- 所有输出 JSON 经 `encoding/json` 序列化：map 键自动排序，切片按声明/排序顺序；
  报告含 `canonical_hash`（对除哈希外的报告内容取 SHA-256）。
- 合成数据全部由固定字面量或 `cmd/genfixtures` 的下标算术生成（无随机数、无时钟）；
  黄金文件由当前 CLI 生成，`TestGoldenReports` 逐字节重算比对，`TestScaleDeltaMetric`
  逐字节比对 delta 黄金。
- 重新生成黄金（仅在有意变更语义时）：

```powershell
go build -o dist/logreview.exe ./cmd/logreview
foreach ($c in 'basic','divergence','inconsistent-deprecation','inconsistent-combo','violation','missing-evidence','tiny-all','scale') {
  .\dist\logreview.exe check "testdata/cases/$c/case.json" --out "testdata/cases/$c/report.golden.json"
}
.\dist\logreview.exe equiv testdata/cases/divergence/case.json --out testdata/cases/divergence/equiv.golden.json
.\dist\logreview.exe delta testdata/cases/scale/case.json --target entry:direct-07 --out testdata/cases/scale/delta.golden.json
```

## 目录结构

```
cmd/logreview/        CLI：check / equiv / delta / schema（含进程内端到端测试）
cmd/genfixtures/      规模用例的确定性生成器
schema/               公开合成 JSON Schema（go:embed 进 CLI）
internal/model/       语法类型、JSON 加载（含种子适配）、组合规范化、声明级校验
internal/retention/   保留层格与上限判定
internal/combo/       合法组合展开/规范键
internal/mapping/     路径解析、条件、合并、缺省、声明编译与求值（唯一语义参考）
internal/proof/      内容寻址证明图、指纹、快照 diff
internal/review/      brute/shared 分析、check 聚合、等价证明、发布范围、删除 delta
testdata/cases/       8 个确定性用例 + 黄金报告（report/equiv/delta .golden.json）
scripts/verify.ps1    一键 gofmt/vet/build/test/CLI 冒烟
task/                 任务冻结材料（PROMPT.txt、sample.json），只读未改
```

## 验收对照

| 任务要求 | 落地位置 |
|---|---|
| Windows 上运行的 Go 离线审查器 | `cmd/logreview`，纯标准库，`go build` 出 exe；`scripts/verify.ps1` |
| 有限版本化语法 + 公开合成 schema | `schema/logreview-case.schema.json`、`internal/model`、`schema` 子命令 |
| 两套合成配置 + 声明的合法启用组合 | 每个用例 `config_sets` 两套；`allowed`/`all_combinations`；8 用例 |
| 必保留字段在所有合法组合下持续存在 | `required_persistence` check，跨 combos×records 聚合 + 反例 |
| 受保护字段只能到指定留存层 | `retention` 格 + `protected_retention` check + 来源 cap 合并 |
| 重命名 / 嵌套缺省 / 条件投影 / 声明式合并 | `internal/mapping` 及 `mapping_test.go`，basic/violation/tiny 用例 |
| 两版来源与保留等级等价，或首次分歧条目 + 发布范围 | `review/equiv.go`、`divergence` 用例与 `equiv.golden.json` |
| 区分规则不一致 / 可证合规 / 实际缺证 | 四种 verdict + 三类 check 状态；4 个专门用例与 CLI 退出码 |
| 多版本共享中间定义、废止时点不得提前 | `defs`/`use_def`/`def_lifecycle` + `DEPRECATION_MOVED_EARLIER` |
| 小用例独立展开全部组合 | `runBrute` + `ComboExpansion`；tiny-all=4、basic=6 |
| 规模输入重用共享表示 | `proof.Graph` 内容寻址节点与 memo 命中；scale 自动 shared |
| 删除一项声明后实际改变的证明节点计数 | `review/delta.go`；锁定 411（2 changed + 409 removed） |
| 公开 schema、确定配置集、可复算保护结论 | 固定 fixture + 逐字节黄金测试 + canonical hash + verify 脚本 |
