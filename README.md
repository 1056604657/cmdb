# 多云 CMDB

[查看演示截图及离线版下载说明](docs/demo/README.md)

公司内部的资产、网络、自动化、成本和补丁管理平台。百度智能云与火山引擎在同一迭代交付适配器、模型、资产界面和回归用例。平台代码放在 [1056604657/cmdb](https://github.com/1056604657/cmdb)，业务 Playbook 继续保存在公司 GitLab。

**v0.13 使用 Go + Gin + GORM + PostgreSQL，Vue 3 + TypeScript 独立构建。** 核心 API 和采集器无需 Python 或前端文件。当前实现账号权限、双云资产、关系拓扑、采集和变更记录。仅在公开文档与合成数据上验证，未使用公司云凭据。

[v0.11 至 v0.13 双云关系修复、资源详情与拓扑升级](docs/asset-0.13.md) · [v0.10 云账号筛选与管理员权限](docs/account-iam.md) · [v0.9 账号全景、业务归属与采集核查](docs/release-0.9.md) · [v0.8 全局搜索、侧栏预览与影响分析](docs/asset-explorer.md) · [v0.7 手动采集、定时计划和跨资产返回](docs/asset-sync.md) · [v0.6 资产关系图与标签](docs/asset-paths.md) · [OpenAPI](contracts/openapi.yaml)

从旧版升级时先运行新版 `./cmdb init`，再对每个账号和地域重新采集一次。详见[升级与验证](docs/asset-0.13.md#从-v010-升级)。

在资产台账的标签框输入 `service=api-gateway` 并回车，打开一台服务器，切换到「关系拓扑」标签。点击负载均衡节点可以切到整个入口，比较不同转发分支。

## 本机体验

安装 Docker Compose v2，在项目根目录通过 Bash 启动演示环境。首次启动生成本机数据库密码，自行设置 ops 登录密码。重复启动使用同一组值，数据库存放在 Compose 卷中。

```bash
export DB_PASSWORD="$(openssl rand -hex 24)"
read -rsp '本机 ops 初始密码（12 到 72 字节）' CMDB_BOOTSTRAP
export CMDB_BOOTSTRAP
docker compose up --build
```

访问 http://127.0.0.1:9361/ 。搜索 10.20.1.11 并选择云服务器，沿两台主机查看各自的集群、云盘和后端。Compose 默认仅用于本机演示。单独运行任一项目、替换公司前端、生成离线样例及测试方法见[交付说明](docs/release-0.5.md)。

| 目录 | 责任 |
| --- | --- |
| [backend](backend) | Go 服务、Casbin 授权、OIDC 令牌验证、采集器、数据库和集成测试 |
| [frontend](frontend) | 独立 Vue 项目，支持替换整个目录 |
| [contracts](contracts/openapi.yaml) | OpenAPI 3 接口定义 |
| [lab](lab) | 独立 SQL 和 Ansible 实验 |

## 首个功能是账号级资源管理

打开一个云账号就能查清资源清单、详细配置、技术隶属、业务与费用归属、上下游依赖、策略和历史。以子网 → VPC、BCC ↔ CCE、BLB → 监听 → 服务器组或 IP 组 → 成员、安全组双向规则作为首批验收场景。网络路径是其中一个视图。未采到的产品与证据必须显式标明。

已加入 50 个独立会话的 HTTP 测试及数据库基准。完整平台仍按[容量方案](docs/capacity.md)单独验收。

| 文档 | 用途 |
| --- | --- |
| [开发计划](docs/plan.md) | 里程碑、首个迭代、工作量假设、交付条件和风险 |
| [双云模型与多接口采集契约](docs/cloud-model.md) | 88 项读取操作、129 项统一字段、两家厂商的差异与来源优先级 |
| [接口清单](model/sources.csv) · [采集依赖](model/collection-plan.csv) · [响应路径](model/response-fields.csv) · [字段对照](model/field-map.csv) | 按 source_id 关联，逐项回查官网文档 |
| [资产中心交互原型](docs/asset-demo.html) | 下载 HTML 后离线打开，17 个合成对象可搜索和双向跳转，无需服务或凭据 |
| [账号全景与资源档案](docs/assets.md) | 5 个用户入口、分产品字段清单、归属管理、覆盖率核对 |
| [资源关联与接口依据](docs/relationships.md) | 资源关系图、BCC 与 CCE、两类后端组、策略和反查、入库约束 |
| [容量与 50 并发](docs/capacity.md) | 部署与连接预算、负载、通过条件、数据库实测与边界 |
| [平台架构与权限](docs/platform.md) | 系统架构图、账号与数据范围、审计、关键表和接口 |
| [云接入与网络拓扑](docs/network.md) | 两家官方 SDK 对照、资源关系图、入站和出站判定 |
| [自动化、成本与安全](docs/modules.md) | 选机执行、月度费用归因、每日巡检与厂商补丁建议 |
| [测试与上线](docs/validation.md) | 无常驻测试环境时的复现步骤、验收场景、灰度与回退 |

## 离线查询

在仓库根目录运行 `python3 model/render.py > cloud-model.html` 即可生成独立的双云字段查询页。用浏览器打开，按资源类型、接口、字段名或 JSON 路径查找。只有点击官网来源链接时才需联网。

## 本地验证

有 Docker、Make 和 Bash 即可运行 `make lab`。用 `make lab-model` 验证双云模型、官方示例路径和合成响应。用 `make lab-bench` 运行独立的 50 客户端数据库基准。安装 [实验依赖](docs/validation.md#本地复现) 后运行 `make lab-ansible`，可再验证从临时数据库选机到执行本地 Playbook 的过程。全部输入均为合成数据，无需云账号、GitLab、SSH 密钥或公司网络。

请勿将真实云密钥、私钥、生产资产快照、账单或巡检清单提交到仓库。
