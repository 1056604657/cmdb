# 多云 CMDB

公司内部的资产、网络、自动化、成本和补丁管理平台。百度智能云与火山引擎在同一迭代交付适配器、模型、资产界面和回归用例。平台代码放在 [1056604657/cmdb](https://github.com/1056604657/cmdb)，业务 Playbook 继续保存在公司 GitLab。

**v0.4 已有可运行的双云资产服务。** 使用公开接口文档、官方 SDK 和合成数据开发。无需云账号或密钥。当前打通用户权限、只读采集、台账、拓扑和变更历史。两家云的真实响应、权限与可用性尚未验证，暂不用于生产。

## 快速体验

使用 Python 3.12，在仓库根目录执行以下命令。

```bash
python3 -m venv .venv
. .venv/bin/activate
python3 -m pip install -r requirements.txt
make offline
```

打开生成的 `cmdb-offline.html`。搜索 `10.20.1.11` 并筛选云服务器，查看两家云各自的集群、云盘和后端成员。点击关系拓扑中的节点继续追踪。离线包仅包含合成数据。

运行 `make demo` 可在本机启动支持登录和角色配置的演示服务。首次按终端提示给测试用户 `ops` 设置本地密码，访问 http://127.0.0.1:9361/ 。[运行与验证说明](docs/release-0.4.md)列出 PostgreSQL 配置、支持范围、API、压力测试与当前限制。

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
