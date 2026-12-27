# 双云资产数据模型与多接口采集契约

> [v0.4 已实现能力与测试结果](release-0.4.md)单独记录。下文保留设计目标与独立实验。

[开发计划](plan.md) · [资产目录](assets.md) · [资源关系](relationships.md) · [架构与授权](platform.md)

## 1. 为什么现在就要有两个适配器

今年上线百度智能云时就以火山引擎样本验证同一套查询。页面和下游模块统一使用内部资源 ID 与通用类型。适配器负责请求、分页、转换和补采。明年接入火山账号先开只读影子采集，验证差异后发布，无需把 BCC 表整体迁成 ECS 表。

**离线查询**。在仓库根目录运行 `python3 model/render.py > cloud-model.html`，打开生成的 HTML 即可搜索接口、上游依赖、字段与官方出处。

**核对范围**。依据双方官网公开的请求参数、响应说明和示例，整理了 85 个文档页面中的 88 项读取操作，百度与火山各 44 项。重点是计算、存储、集群、网络、安全策略与负载均衡。部分文档包含多个读取操作。这里的统计不代表云产品覆盖率，也不能证明账号有权限或示例覆盖全部字段。

| 设计资料 | 用法 |
| --- | --- |
| [官方接口清单](../model/sources.csv) | 通过 source_id 找厂商、产品、版本、操作、分页方式及原文链接。service 对百度表示文档产品，对火山取示例 Service。签名和实际服务域名必须另外核对 |
| [采集依赖表](../model/collection-plan.csv) | 每个操作的上游、请求上下文、返回对象定位路径和用途。减号表示从账号范围启动，竖线分隔多个可触发采集的上游。定位字段需结合父级和作用域使用 |
| [响应字段索引](../model/response-fields.csv) | 2,318 项“接口 + 示例路径”。同名路径跨接口分别统计。数组用 []，空数组不猜元素类型，排除火山通用 ResponseMetadata。只登记结构，不保存示例值 |
| [双云字段映射](../model/field-map.csv) | 22 类对象、129 个通用属性，118 项列出两侧路径，11 项仅列已核对的一侧。空白只表示缺少可直接对照的路径。多源优先级见下文 |
| [PostgreSQL 参考结构](../model/schema.sql)与[合成回放](../lab/model.sql) | 空库执行 `make lab-model`。验证字典、作用域、原生响应片段和关键约束。尚未实现线上采集器、完整授权和发布调度 |

**证据等级**。76 项可直接解析官方示例的 JSON 正文，12 项标为 `edited-example`，仅对文档排版中的引号、标点、缺少括号或裸占位符做结构整理。占位符类型不明时记 unknown。生产解析器应拒绝错误响应并保留失败记录，不能运行这些文档清理规则。示例类型不能覆盖参数表定义。字段索引的 review 和 redact-review 表示等待审核及脱敏，默认不自动入库。exclude-value 和 envelope 禁止作为资源属性。下一页令牌只在短期任务状态中使用。

## 2. 身份、属性、关系与证据

| 层 | 主键或约束 | 解决的问题 |
| --- | --- | --- |
| 云范围 cloud_scope | provider + owner_id + region，全球服务显式用 global | 云所有者和采集凭据分离。更换 AK、跨角色读取不改变资产身份。所有者无法核对时先暂存 |
| 资源 resource | 内部 UUID 映射 scope + native_type + parent_key + native_id + generation | 厂商、账号、地域、产品代际、父级局部 ID 和重建代次可区分。IP、业务名和当前凭据不作主键 |
| 采集 collection | 范围 + 接口 + 父级/过滤分区 + 运行键 | 每个分区独立记录页数、观测时间和完成状态。仅完整分区可产生正式证据 |
| 证据 evidence | 批次 + 记录键 + 映射版本 | 记录请求 ID 和对象路径。结构变化可追踪，敏感值不进入原始存档 |
| 属性版本 fact | 资源 + 统一属性 + 生效区间，区间不得重叠 | 保留值、原始单位、来源接口、路径、证据。当前视图同时给出来源分区最近读取状态 |
| 关系版本 relation | 两端 ID + 类型 + 规则或挂载标识 + 生效区间 | 同组、同 IP 的不同端口或多条转发规则可以共存。反查用同一条边，避免复制维护 |
| 引用问题 unresolved_reference | 来源对象 + 目标类型 + 查找条件 + 证据 + 原因 | 没找到、范围外、冲突、目标不唯一均可重试。未核实引用不能直接成为执行目标 |

**身份边界**。集群内的节点和池以集群 ID 作为父级。节点换池只改成员关系。网卡和云盘独立于机器身份，重挂不能新建同一块盘。原生 ID 仅在父级内唯一时才写 parent_key。监听没有原生 ID 时，显式采用 LB ID、协议、地址族、端口或端口段构成的有版本键。无法稳定识别的成员标为候选。生成代次使用可信创建标识或首次纳管时固定的内部代次，不能每次同步生成新值。

**跨账号共享**。原型用复合外键拒绝直接跨范围连边。生产扩展使用经双端核验的共享授权表，记录资源所有者、使用者、共享服务、厂商授权 ID 和有效期，再发布受控跨域关系。授权双方分别过滤。未取得对方证据时只保留本侧可见事实，不能把付款账号当资源所有者。

**查询性能**。证据历史和页面读模型分开。按发布版本更新类型化的主机、网卡地址、磁盘挂载、节点、监听、转发、组成员和策略规则表，把名称、状态、规格、业务与关键关联投影到索引列。异构低频属性用经过白名单审查的 JSONB。列表不逐行拼全量属性历史。该读模型和真实授权路径要单独完成[50 用户验收](capacity.md)。

## 3. 一台服务器如何由多个接口拼出完整档案

| 所需事实 | 百度云读取路径 | 火山引擎读取路径 | 发布规则 |
| --- | --- | --- | --- |
| 实例身份与配置 | [BCC 列表](https://cloud.baidu.com/doc/BCC/s/Xjwvyodmx) 的 instances[] → [单机详情](https://cloud.baidu.com/doc/BCC/s/sjwvyoeqr) 的 instance | [DescribeInstances](https://docs.volcengine.com/docs/ecs/describeinstances?lang=zh) 的 Result.Instances[] → [DescribeInstanceTypes](https://docs.volcengine.com/docs/ecs/describeinstancetypes-queriesthelistofinstancetypes?lang=zh) | 用同作用域的原生 ID 合并。实例实际配置优先，规格上限单列，缺失的到期时间不能抹掉已知值 |
| 所有网卡与地址 | [按实例查网卡](https://cloud.baidu.com/doc/BCC/s/Glftbscbp) + [按 VPC 枚举](https://cloud.baidu.com/doc/VPC/s/Okknfjt6o) → [网卡详情](https://cloud.baidu.com/doc/VPC/s/6kknfn5m8) | [DescribeNetworkInterfaces](https://docs.volcengine.com/docs/virtual-private-cloud/describe-network-interfaces-queryinganetworkinterfacelist?lang=zh) → [DescribeNetworkInterfaceAttributes](https://docs.volcengine.com/docs/virtual-private-cloud/describe-network-interface-attributes-queryingthedetailsofthenetworkinterface?lang=zh) | 主机摘要只作线索。网卡归属、主辅 IP、IPv6、普通组和企业组分集合。托管接口允许无主机 |
| 盘、镜像和快照 | [云盘清单](https://cloud.baidu.com/doc/BCC/s/Sjwvyo5be) → [盘详情](https://cloud.baidu.com/doc/BCC/s/1jwvyo4ly)，另取镜像、快照 | [DescribeVolumes](https://docs.volcengine.com/docs/ecs/describe_volumes?lang=zh)、[DescribeImages](https://docs.volcengine.com/docs/ecs/describeimages-queriesimages?lang=zh)、[DescribeSnapshots](https://docs.volcengine.com/docs/ecs/describesnapshots?lang=zh) | 先做全账号盘点，再查挂载。附件中保存设备与实例引用。未挂载、已释放源盘、共享镜像保留来源 |
| 是否属于容器集群 | [集群](https://cloud.baidu.com/doc/CCE/s/pkgajvx7b) → [节点](https://cloud.baidu.com/doc/CCE/s/1kgajrjwl)，结合[节点池与池成员](https://cloud.baidu.com/doc/CCE/s/fkgajuzkj) | [ListClusters](https://docs.volcengine.com/docs/vke/listclusters?lang=zh)、[ListNodePools](https://docs.volcengine.com/docs/vke/listnodepools?lang=zh)、[ListNodes](https://docs.volcengine.com/docs/vke/listnodes?lang=zh) | 节点清单建主记录，池成员做交叉检查。虚拟、外部或无池节点独立展示 |
| 被哪些负载均衡使用 | 从经典后端、应用型服务器组和 IP 组反查 | CLB、ALB、NLB 按产品区分实例、网卡、端点 | 按成员 ID、目标类型和有效期建反向索引。入口域名和端口必须有监听或策略证据 |
| 绑定和实际规则 | [普通组详情](https://cloud.baidu.com/doc/VPC/s/4m20c3qkh)、[企业组](https://cloud.baidu.com/doc/VPC/s/Cl5jbuluf)、[BLB 绑定](https://cloud.baidu.com/doc/BLB/s/5mv6dzsyp)、[子网 ACL](https://cloud.baidu.com/doc/VPC/s/fjwvyu6hr) | [组清单](https://docs.volcengine.com/docs/virtual-private-cloud/describe-security-groups-queryingasecuritygrouplist?lang=zh) → [组详情](https://docs.volcengine.com/docs/virtual-private-cloud/describe-security-group-attributes-queryingthedetailsofsecuritygroup?lang=zh)、[ACL 详情](https://docs.volcengine.com/docs/virtual-private-cloud/describe-network-acl-attributes-querying-network-ac-ldetails?lang=zh) | 网卡、实例、LB 各自保留绑定来源。规则展开不直接等于公网可达 |
| 出入口与路由 | 子网、[路由表](https://cloud.baidu.com/doc/VPC/s/jjwvyuh0v)、路由规则、EIP、NAT、[SNAT](https://cloud.baidu.com/doc/VPC/s/Pki4cq2nu)、[DNAT](https://cloud.baidu.com/doc/VPC/s/Hki4cf6bf) | 子网、[路由表](https://docs.volcengine.com/docs/virtual-private-cloud/describe-route-table-list-queryingaroutetablelist?lang=zh)、[条目](https://docs.volcengine.com/docs/virtual-private-cloud/describe-route-entry-list-queryingarouteentrylist?lang=zh)、EIP、网关及两类转换规则 | 绑定类型决定目标。出口可能为地址池，目的范围需要综合策略、路由和回程证据 |

**单机页面不产生实时 API 扇出**。适配器先按账号、地域、产品批量取清单，按变更、缺字段、过期时间补详情。共享安全组、规格、监听和子网在一轮只查一次。关键关系做反向索引。CVE、作业和费用通过内部资源 ID 访问，保留各自的更新时刻。

## 4. 四组必须按厂商解析的差异

1. **规格与单位**。百度用 `instance.spec` 表示具体规格，`instanceType` 另存。火山用 `InstanceTypeId`。百度[附录](https://cloud.baidu.com/doc/BCC/s/6jwvyo0q2)把内存和盘标为 GB，火山内存为 MiB，盘为 GiB，盘 Size 示例为字符串。严格解析数字但保留原始值与单位。先核对计量口径再做跨云汇总。百度详情中 `nicInfo.ips[].primary` 的示例为字符串，独立网卡的 primary 为布尔值。仅显式白名单转换，未知标记不能当真。
2. **节点所属**。百度从 `instancePage.instanceList[].spec.cceInstanceID` 建节点，`spec.clusterID` 指向集群，`spec.instanceGroupID` 指向池，`status.machine.instanceID` 结合 machineType 指向底层资源。火山逐项取 `Result.Items[].Id / ClusterId / NodePoolId / InstanceId / IsVirtual`。任何一侧都不能把节点 ID 直接当主机 ID。
3. **流量转发**。应用型 BLB 先按 blbId 查监听，再带 port 与协议查询[转发策略](https://cloud.baidu.com/doc/BLB/s/Umrlvoucx)。服务器组用 blbId + sgId 查[成员](https://cloud.baidu.com/doc/BLB/s/Lmrlvovhs)，独立 IP 组用 blbId + ipGroupId 查[地址成员](https://cloud.baidu.com/doc/BLB/s/Zmrlvowy5)。这里的 sgId 表示服务器组。IP 组引用字段在 SDK 有定义，所阅策略示例只展示服务器组，待实测 IP 分支。火山 [CLB 组详情](https://docs.volcengine.com/docs/load-balancer/describe-server-group-attributes-queryingtheservergroupdetails?lang=zh) 的组类型与成员类型分层。Servers[].ServerId 是成员标识，成员 Type 为 ecs 时 InstanceId 指主机，为 eni 时指网卡。[ALB](https://docs.volcengine.com/docs/load-balancer/describe-server-group-backend-servers?lang=zh) 补查分页后端，[NLB](https://docs.volcengine.com/docs/load-balancer/describe-nlb-server-group-attributes-viewing-the-server-group-details?lang=zh) 独立解析。规则为 Redirect 时不能把旁边的 ServerGroupId 当 Forward。没有可证明归属的 IP 成员只建端点。
4. **访问策略**。百度[规则附录](https://cloud.baidu.com/doc/VPC/s/9jwvyubqq)允许单端口、范围和离散表达式，保存原文并解析成多段，区分普通组、企业组的动作与优先级。火山 Permissions[] 读取 Direction、Protocol、PortStart/PortEnd、Policy、Priority 及地址、引用组或前缀列表。未知协议或条件输出“待核实”。从网卡查到组 ID 只能证明绑定，未拿到详情时规则覆盖仍为未知。

## 5. 批次、对账与失败语义

- **分页按操作定义**。BCC 的 marker/maxKeys 与 CCE 的 pageNo/pageSize 分开。火山 ECS 用 NextToken/MaxResults，实例每页上限 100，VKE 用 PageNumber/PageSize。两家按实例 ID 过滤的上述主机列表都支持最多 100 个 ID，这不等于所有产品都有同一上限。部分火山接口仍列旧分页方式，选一种到底。重复游标、非法计数、缺页、超时和无权限均不得发布为空。
- **取数预算**。例如 500 台 ECS，按每页 100 条且页面都满时，主机列表需要 5 次请求。网卡、盘和组独立分页。20 个不同安全组最多触发该轮 20 个首次详情任务，重试另计。按厂商、账号、地域和操作分配限速，按父级保存续跑点，不设全云统一 QPS。
- **字段合并**。先验证来源、对象、权限和时间，再比较同字段的权威程度。实例规格以实例 API 为准，挂载以盘/网卡 API 为准，节点关系以集群节点为准，转发以监听与规则为准。相同权威来源选有效时间较新且批次完整者。跨接口严重冲突进入待核对，保留上一可信值并标记。字段缺席、显式 null、空数组、0 和 false 分别处理。
- **删除只在有证据时发布**。完整无过滤清单连续两轮缺失才关闭资产，单个父级成员变更只影响该关系。部分失败只更新覆盖状态。批准写入的值和关系随同一发布版本切换。补采某一分区不重置其他来源的新鲜度。
- **文档不一致要留测试**。百度云盘列表参数表写 isTruncated，示例为 truncated。接入时对两种拼写分别做契约回放，冲突或缺少可靠终止信号时停止并标记不完整。不能仅凭官方示例中某个属性为空就断言产品没有这项能力。
- **敏感字段**。VKE 节点响应可能含 PreScript、InitializeScript，策略与模板可能带自定义参数。即使当前接口返回也不保留内容。客户端令牌、脚本、认证数据、私钥和任何凭据都不进入资产详情、日志或证据。生产需额外实现严格允许清单和递归脱敏。

## 6. 接入顺序与可验证边界

**第一阶段**。在无凭据环境用两个厂商的合成响应运行离线回归。覆盖接口路径和依赖、主机列表补详情、节点与主机身份、主辅地址、未挂载盘、规则方向、转发与重定向、隔离和失败批次。SQL 验证只覆盖选定分支，未实际请求这 88 项接口。

**百度首次联调**。每种在用产品从只读单地域开始，确认 API 端点与权限、分页上限和真实空值，逐项标记已验证、未授权或不支持。比对未挂载资源、无池节点、经典型和应用型 LB，优先补未枚举的 ACL、其余监听协议、伸缩组、备份及业务实际依赖。资产数量与关系分别对账。

**火山上线前**。使用独立作用域做影子同步，保持同一查询契约，先验 ECS、VKE、存储、网络、安全和不同负载均衡产品，再验证费用归属及下游查询。两边同 ID 与重叠 IP 不允许自动合并。真实账号、速率和产品开通状态尚未验证，数据库、缓存、对象存储等其他产品需要沿同样流程补齐官方字段映射。
