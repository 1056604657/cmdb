# 资产关联 · 从云接口到可追溯的详情页

[资产目录](assets.md) · [网络与账单 SDK 清单](network.md) · [授权和数据模型](platform.md)

## 1. 同一批资源的不同视角

图中为合成配置。线条表达资源间的事实，箭头标签说明方向。每条边都支持从另一端反查。流量图、部署树和策略图分别投影这些事实，避免把控制关系误当作流量路径。

```mermaid
flowchart TB
    BLB["应用型 BLB"] -->|"配置"| L["HTTPS 443"]
    L -->|"优先级 10"| R["域名与路径规则"]
    R -->|"转发"| G["服务器组 orders"]
    G --> M["成员 8443 / 权重 80"]
    M -->|"实例 ID"| VM["BCC web-01"]
    L -->|"默认动作示例"| I["IP 组 fallback"]
    I --> E["IP 成员 10.0.2.30:9443"]
    E -.->|"待核实归属"| X["独立地址端点"]
    C["CCE 集群"] --> P["节点池"]
    P --> N["CCE 节点"]
    N -->|"运行于"| VM
    VM --> D["系统盘与数据盘"]
    VM --> A["主网卡"]
    A --> S["子网"]
    S --> V["VPC"]
    BLB -->|"绑定"| SG1["入口安全组"]
    A -->|"绑定"| SG2["后端安全组"]
    SG2 --> IN["入站规则"]
    SG2 --> OUT["出站规则"]
```

## 2. 从五个对象开始做穿透查询

| 从哪里点入 | 直接展示 | 下钻与反向查询 |
| --- | --- | --- |
| 子网 s1 | VPC、可用区、CIDR、剩余地址、路由表、ACL | 关联的网卡与地址使用者，包括云主机、BLB 和数据库。点 VPC 可查看同域其他子网 |
| BCC web-01 | 主机规格、业务负责人、云项目、节点身份、CCE/节点池、盘、网卡、组和标签 | 反查所有承载流量的监听、命中策略、组与成员端口。一个实例有多条记录时逐条展示 |
| CCE 订单集群 | 版本、网络、节点池、节点和实际承载主机、就绪数、异常节点 | 选节点查看 BCC，并查看该主机的磁盘与策略。区分未入池、外部节点和暂未采到 |
| BLB 订单入口 | 每个监听的前端协议/端口、条件、优先级、默认动作、证书、绑定的安全组 | 逐条列出服务器组、IP 组、直挂后端、权重、健康检查、目标 IP/端口、目标实例和所属集群 |
| 安全组 sg-web | 规则总览与入站、出站两个列表，组引用和绑定对象分栏 | 从规则反查受影响的网卡、实例、负载均衡和业务。从机器查看每条规则的来源与绑定层级 |

### 2.1 子网、网卡和 IP

以子网返回的 VPC ID 建立从属关系，网卡按子网引用建边，主辅地址独立记录地址族、分配时间与释放时间。云服务直接引用子网时保留直接引用，不能假设必有可见网卡。IP 查询限定云、账号或明确共享授权、网络域、地址族和有效时间。子网包含某 IP 仅是候选证据。跨 VPC 同地址或历史复用时禁止自动合并。

### 2.2 CCE 与云主机

- 按集群分页采集节点和实例组，再按实例组拉成员。保留集群 ID、池 ID、CCE 节点 ID、底层机器 ID/UUID、节点角色、创建时间和状态。将“节点属于集群”“节点加入节点池”“节点由哪台主机承载”分别存储。无池节点保留集群直连。
- 核对同云、所有者、地域和实例 ID，必要时再校验 UUID 与时间。CCE 节点 ID 与 BCC 实例 ID 属于不同命名空间。Kubernetes Node UID 与云上节点身份也分开。IP、主机名和标签只能提供候选。
- 同一台 BCC 回收后被重新纳管，旧关系关闭并保存旧节点 ID。出现两个有效集群的冲突先保留原始证据，标记待核对。集群查询无权限时，BCC 页面显示“集群信息受限”，不能写成“未加入集群”。
- 仅开通云 API 时可展示云侧节点。需要查询 Pod、Service 或真实工作负载时，另接 K8s API，使用只读、按命名空间授权的采集器。分开标记控制面和集群内对象的完整性。

### 2.3 从 BLB 追到最终目标

| 前端 | 条件与顺序 | 动作 | 后端展示 |
| --- | --- | --- | --- |
| HTTPS 443 | 优先级 10，orders.example.test，/api | 服务器组 orders | 组端口 8443 → 成员 web-01 / 10.0.1.7，权重 80，健康状态与时间 → CCE 集群 |
| HTTPS 443 | 默认动作 | IP 组 fallback | 成员 10.0.2.30:9443，权重 20，未解析到云实例，仍显示地址与端口 |
| 经典型 TCP 9000 | 默认直挂 | 后端列表 | 保留后端原生 ID、目标端口与状态，不虚构服务器组 |

示例用于定义展示结构，具体动作组合和产品支持范围需实测。经典型、应用型和新代产品分别解析。监听的默认动作与条件规则并存。重定向、固定响应等终止动作应明确标出，没有转发目标不属于采集错误。

- 规则、后端组、组端口、成员、健康状态分别存储，使用父对象与原生 ID 定位。保留域名、路径、条件组合、优先级、协议、证书引用、转发端口、成员端口、权重和健康探测配置。相同 IP 不同端口、同一成员被多个组使用都要保留。
- 有实例 ID 时直接关联。只有 IP 时先生成独立端点，能证明网络域、时间与唯一地址分配时再关联网卡。跨云、专线、Pod 或外部目标不强行匹配 BCC。健康未知与健康失败分开，权重与实际流量占比也分开。
- 反查示例为“BCC → 成员 → 服务器组 → 转发规则 → 监听 → BLB → 域名”。若域名来自 DNS 而未采集，显示到已证实的最远一跳。一个组被多条规则复用时列出所有路径，保留规则 ID，避免按实例去重丢失端口或域名。

### 2.4 安全组出入站

绑定对象和方向都要显式保存。BLB 入口安全组、实例安全组、网卡安全组、企业安全组及子网 ACL 分开。列表按方向过滤，逐条呈现动作、优先级、协议、端口段、源和目的地址或组、地址族、状态、备注、引用对象和生效范围。厂商没有返回的字段标为未知或按已核实的产品默认值注明依据。

从任一资源可以查看“直接绑定”“通过网卡等关联”“规则引用”三个集合。若多个组有重叠规则，原始规则均可展开。合并后的解释必须遵循产品的状态性、优先级和默认策略。完整流量判断见[路径算法](network.md)。云防火墙、ACL、主机监听等缺失时不把单条放行规则标为已对外开放。

## 3. 已核对的官方 SDK 入口

以下为追加核对的源码入口，与[已有的双云网络接口表](network.md)配套。源码核对与真实账号联调分开记录。实现前按实际产品代际确认端点、可用区域、所需只读动作、分页和空值语义。

| 对象 | 源码依据 | 映射重点 |
| --- | --- | --- |
| 百度 CCE | [旧版 ListClusters / ListNodes](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/cce/cce.go)、[v2 的 ListInstancesByPage、ListInstanceGroups、ListInstancesByInstanceGroupID、GetInstance](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/cce/v2/ccev2.go)、[结构体](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/cce/v2/model.go) | SimpleInstance 的 CCEInstanceID、InstanceID、InstanceUUID 和 ClusterID 分开。用 Machine 详情和实例组成员复核 |
| 火山 VKE | [ListClusters](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/vke/api_list_clusters.go)、[ListNodePools](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/vke/api_list_node_pools.go)、[ListNodes](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/vke/api_list_nodes.go) | ClusterId、NodePoolId、InstanceId 映射统一的集群、节点池、底层实例，保留节点本身 ID |
| 百度应用型 BLB | [实例](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/appblb/appblb.go)、[DescribeAppAllListeners / DescribePolicys](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/appblb/listener.go)、[字段定义](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/appblb/model.go) | AppPolicy 保留 GroupType、AppServerGroupId、AppIpGroupId、RuleList、Priority、FrontendPort、BackendPort |
| 两种后端组 | [DescribeAppServerGroup / DescribeBlbRs](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/appblb/appservergroup.go)、[DescribeAppIpGroup / DescribeAppIpGroupMember](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/appblb/appipgroup.go) | 服务器成员有 InstanceId、PrivateIp 和 PortList。IP 成员保留 MemberId、Ip、Port、PortList 与权重 |
| 安全组绑定 | [经典型 BLB](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/blb/securitygroup.go)、[应用型 BLB](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/appblb/securitygroup.go)、[BCC](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/bcc/client.go) | DescribeSecurityGroups 与 GetSecurityGroupDetail 分层对照，核对方向和引用组。企业组能力单独联调 |
| 火山负载均衡 | [CLB 监听](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/clb/api_describe_listeners.go)、[规则](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/clb/api_describe_rules.go)、[组详情](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/clb/api_describe_server_group_attributes.go)、[ALB 组](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/alb/api_describe_server_groups.go) | ServerId 是成员 ID。按成员 Type 判断 InstanceId 指主机还是网卡，独立 IP 另存端点 |
| 百度存储 | [BCC 的 ListCDSVolume / ListSnapshot / ListImage](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/bcc/client.go)、[BOS 的 ListBuckets 及桶配置](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/bos/client.go) | 区分挂载、创建来源、快照、桶配置和目标引用，桶位置按服务返回解析 |
| 百度数据库和缓存 | [RDS 的 ListRds / GetDetail / GetBackupList](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/rds/rds.go)、[SCS 的 ListInstances / GetInstanceDetail / ListSecurityGroupByInstanceId](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/scs/scs.go) | 实例、备份、安全策略和端点分开。获取元数据无需读取业务内容 |

## 4. 入库和追溯设计

| 结构 | 设计约束 |
| --- | --- |
| type_schema / field_definition | 版本化登记显示名、字段路径、类型、单位、枚举、适用条件、来源优先级、敏感级、可检索性和字段授权。新增未知字段先隔离检查 |
| resource / resource_version | 内部 UUID 固定，云端自然键含所有者、地域或全局、原生类型、必要父级和外部 ID。原生 ID 复用时按创建标识区分生命周期。公共列与可检索字段结构化，专属配置用受约束的 JSONB |
| address_assignment / node_membership / lb_action / backend_member / policy_rule | 高频关系专表化，保存网络域与地址分配区间，节点池归属，规则动作与端口，成员权重和规则方向。健康时序独立，不让每次探测制造配置版本 |
| relation_type / relation_version | 定义允许的端点类型、正反向名称、基数、方向、证据与生效区间。唯一键含关系类型、两端资源与来源子对象键。保留平行边，建立正反向索引 |
| observation / reference_issue | 保存采集批次、来源 API、请求 ID、字段路径、观测时间、脱敏摘要、未匹配外部键、候选和失败原因。补采后重算受影响项 |
| release / coverage | 每个范围和类型记录已完成的分页、详情覆盖、最新可用版本和刷新时间。发布清单固定本次读到的版本集合，跨页和图表共享 release_id |
| ownership / visibility / owner_history | 分别表示云所有者、可见账号、业务团队、费用分摊和当前授权。共享资源按原生对象去重，不能由于同 IP 或同名合并 |

**采集流程**。先发现账号和产品，再拉清单、批量详情和子资源，分区暂存，解析引用并检查基数，然后事务发布快照、更新搜索索引与反查缓存。限制并发和重试，接口不支持批量时分队列补采详情。只读页面不触发逐行云请求。暂时缺失的字段不能覆盖最近可信值，旧值必须带时间和状态。跨产品采集不同时按证据时间展示，不能伪装为同一瞬间。

**变更和修复**。用有效时间与采集时间区分“何时生效”和“何时得知”。确切时间未知就保留观测区间。成员替换、移池、解绑、跨业务转交均关闭旧边并开新边。重放同一输入不重复造版本。人工纠正作为带理由、审核和到期的单独覆盖层，云事实保持可追溯。全量失联或异常缩量时冻结删除发布，恢复后按[采集策略](network.md)重新校准。
