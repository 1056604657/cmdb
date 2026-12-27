# 资产接入与网络关系图

[开发计划](plan.md) · [双云字段与采集](cloud-model.md) · [系统架构与授权](platform.md) · [资源总目录](assets.md)

本篇是资产中心的网络专项。集群隶属、存储、业务归属、应用型 BLB 的服务器组与 IP 组、负载均衡安全组及反查规则见[资源关联设计](relationships.md)。

## 1. 从实例详情看网络

下图仅用保留示例地址展示一台有两张网卡的 BCC。选择“入站”查看端口映射，选择“出站”查看源地址转换和允许的目的范围。直绑 EIP 与 NAT 分属不同网卡的示例路径，实际是否生效取决于路由和厂商规则。

```mermaid
flowchart TB
    SRC["来源 198.51.100.0/24"] -->|"TCP 443"| PUB["共享 EIP 203.0.113.8"]
    PUB --> DN["NAT n1 / DNAT d1"]
    DN -->|"TCP 8443"| CHECK["子网 ACL + 安全组 sg-web"]
    CHECK --> P1["网卡 eni-1 / 10.0.1.7"]
    P1 --> VM["BCC web-01"]
    D["直绑 EIP 203.0.113.20"] -.->|"绑定关系"| P2["网卡 eni-2 / 10.0.2.7"]
    P2 -.-> VM
    VPC["VPC v1"] --> SUB["子网 s1 / 10.0.1.0/24"]
    SUB -.-> P1
    P1 -->|"出站策略"| RT["有效路由表 rt1"]
    RT -->|"下一跳 n1"| SN["NAT n1 / SNAT s01"]
    SN --> OUT["出口 EIP 203.0.113.9"]
    OUT --> DST["允许目的范围 192.0.2.0/24 TCP 443"]
```

**交互约定**

- 全局图按云、账号、地域、VPC、子网分层聚合。搜索 IP 时先选账号、VPC 和时间，重叠地址返回多条带范围的结果。双击节点展开，有环路时去重。
- 实例图可切换挂载关系、入站、出站和变更对比。点击 NAT、路由、ACL 或安全组显示命中规则、优先级、方向、端口前后值、源/目的范围、来源批次和时间。共享网关可反查受影响的已授权实例。
- 图与路径表联动，用实线、虚线、图例与文本标识关系类型和可信度。历史时间轴呈现新增、删除、变化。导出图、明细和证据各自鉴权。
- 路径卡示例为“来源 198.51.100.0/24 → 203.0.113.8:443 → d1 → 10.0.1.7:8443，配置允许，主机监听未知”。只知道安全组允许 8443 时，不能推导出公网开放 443。

## 2. 只读 API 接入清单

下面是已核对的**官方 Go SDK 源码入口**，链接固定到核对时的提交。方法存在仅证明可以进一步联调。M0 需实测地域支持、权限、分页、速率、返回值、产品版本和历史窗口。禁止沿用明文 HTTP 默认地址，显式指定经验证的 HTTPS 服务端点并校验证书。

| 资源或证据 | 百度智能云 | 火山引擎 | 统一关系与注意点 |
| --- | --- | --- | --- |
| 计算实例 | [ListInstances / GetInstanceDetail / ListInstanceEnis](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/bcc/client.go) | [DescribeInstances](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/ecs/api_describe_instances.go) | 实例 → 多网卡，保留原生 BCC/ECS 类型及实例状态 |
| VPC、子网 | [ListVPC](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/vpc/vpc.go)、[ListSubnets](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/vpc/subnet.go) | [DescribeVpcs](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/vpc/api_describe_vpcs.go)、[DescribeSubnets](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/vpc/api_describe_subnets.go) | 网卡 → 子网 → VPC，记录 CIDR、可用区和地址族 |
| 网卡、公网地址 | [ListEni](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/eni/eni.go)、[ListEip](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/eip/eip.go) | [DescribeNetworkInterfaces](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/vpc/api_describe_network_interfaces.go)、[DescribeEipAddresses](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/vpc/api_describe_eip_addresses.go) | 网卡 → 主/辅 IP，EIP → 网卡地址、实例、NAT 或负载均衡，按真实绑定对象建边 |
| NAT 和转换 | [ListNatGateway / ListNatGatewaySnatRules / ListNatGatewayDnatRules](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/vpc/nat.go) | [DescribeNatGateways](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/natgateway/api_describe_nat_gateways.go)、[DescribeSnatEntries](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/natgateway/api_describe_snat_entries.go)、[DescribeDnatEntries](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/natgateway/api_describe_dnat_entries.go) | 网关拥有多条规则，规则指向地址池、源子网或私网目标。区分公网及私网 NAT |
| 路由 | [GetRouteTableDetail / GetRouteRuleDetail](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/vpc/route.go) | [DescribeRouteTableList](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/vpc/api_describe_route_table_list.go)、[DescribeRouteEntryList](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/vpc/api_describe_route_entry_list.go) | 子网生效路由表 → 路由条目 → 下一跳，区分显式与默认关联 |
| 安全组、ACL | [ListSecurityGroup / GetSecurityGroupDetail](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/bcc/client.go)、[ListAclRules](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/vpc/acl.go) | [DescribeSecurityGroupAttributes](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/vpc/api_describe_security_group_attributes.go)、[DescribeNetworkAcls](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/vpc/api_describe_network_acls.go) | 网卡/实例与安全组多对多，子网关联 ACL。确认详情接口是否提供完整规则 |
| 负载均衡 | [DescribeLoadBalancers](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/blb/blb.go)、[DescribeAllListeners](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/blb/listener.go)、[DescribeBackendServers](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/blb/backendserver.go) | [DescribeLoadBalancers](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/clb/api_describe_load_balancers.go)、[DescribeListeners](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/clb/api_describe_listeners.go)、[DescribeServerGroupAttributes](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/clb/api_describe_server_group_attributes.go) | 入口 → 监听 → 转发策略 → 后端组 → 目标，应用型负载均衡按独立适配器接入，见关联设计 |
| 费用 | [ResourceChargeItemBill / ResourceMonthBill](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/billing/billing.go)、[字段](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/billing/model.go) | [ListBillDetail](https://github.com/volcengine/volcengine-go-sdk/blob/ecadf4e7fd5a0b7f048924eb63c30daf1d4253e3/service/billing/api_list_bill_detail.go) | 计费项明细与月汇总分开，对账时明确粒度、支付与使用账号，避免叠加 |

**差异需要写进适配器测试**。[百度 VPC 模型](https://github.com/baidubce/bce-sdk-go/blob/0b05c1c2794fa2d70186bb97ed4253fae431f998/services/vpc/model.go)里 SNAT 的 JSON 字段 `publicIpsAddress` 是数组，DNAT 有单端口和端口范围，列表用 `marker / nextMarker / isTruncated`。火山的 SNAT 需区分 `SubnetId`、`SourceCidr`、`EipId` 和 `NatIpId`，DNAT 含 `PortType` 与字符串端口，分页有 `PageNumber / PageSize / TotalCount`。所有协议、空端口和全部端口要按厂商语义解析，保留原值。禁止硬编码“一条 SNAT 等于一个 EIP”。

## 3. 采集和版本发布

1. **发现范围**。从授权账号、区域订阅、产品清单生成采集矩阵。全局产品单独采集。以厂商、账号、地域和产品划分任务。按产品暴露能力标记，清单、详情、规则和计费可分别成功或失败。
2. **分批获取**。建议核心网络每 15 分钟增量或差异拉取，每日全量校准一次。支持事件通知时加速刷新。按厂商配额限流，遇限流或超时采用有上限的退避，鉴权失败告警。循环游标、重复页或异常缩量阻止发布。
3. **归一化**。保留脱敏原始数据引用、请求 ID、采集时间、字段版本和内容摘要。先写暂存资源，再按稳定 ID 连接。只有地址时限定同一网络域和有效期，候选不唯一记为待解析，避免跨 VPC 误连。
4. **发布**。相同输入重放只更新最近观测时间。完整批次事务切换版本，旧边闭合，新边生效。部分失败保留上个成功快照并标过期。连续两次完整全量未见才标删除，明确释放事件须复核。失败、禁用账号或取消地域不能触发批量删除。
5. **生成视图**。维护反向索引和按资源依赖失效的路径缓存。记录各类证据的观测时间和覆盖状态。跨产品观测时间偏差超阈值时标“待重新采集”，保留历史结论供比对。

## 4. 判定入站和出站

**输入**为时间点、实例/网卡、源和目的地址或 CIDR、方向、协议、端口。对未知范围分段求交集与差集，分别输出允许、阻断和未知区间。区间过多时分页并标注不完整。

- **入站**。分别从公网直绑地址、DNAT、负载均衡监听和原生 IPv6 公网路径生成候选。跟踪每跳的源地址变化、端口映射、后端组和目标网卡。根据实际转发方式检查安全组、ACL、云防火墙、返回路由和有状态连接语义。代理型负载均衡的后端来源可能与公网客户端不同。
- **出站**。按网卡源地址和目的前缀选择生效路由表，按厂商路由优先级与最长前缀等规则解析下一跳。分别核对直绑公网、SNAT 源匹配及地址池、IPv6 网关、代理、对等连接或专线。叠加出站策略及必要的回程 ACL，列出目标 CIDR、端口、出口 IP 集合和受限原因。
- **厂商规则**。明确安全组叠加、引用对象、规则顺序、默认动作、ACL 状态性、源地址保留和 NAT 选择规则。按厂商和产品版本维护测试样本。未支持的网关或无法确定优先级时保留候选和缺口，避免错误推断。
- **结果**。单路径输出“配置允许 / 配置阻断 / 无法判定”。任一路径有完整允许证据即可列为可能暴露。只有所有相关路径都已覆盖且明确阻断，才给出整体阻断。缺权限、缺路由或过期证据降级为未知。每个结论附规则和采集批次。
- **观测证据独立展示**。在已获授权前提下，巡检的监听信息可说明端口是否监听，流日志可说明一段时间内的通信。域名和 URL 仅从已接入的 DNS、代理、网关或七层路由数据说明，区分“配置允许的目的范围”与“近期访问过的目标”。没有流量记录无法证明不可达。
