# 多云 CMDB

管理百度智能云和火山引擎的资产清单、网络拓扑、变更历史、费用与账号权限。公司版运行前端、API 和采集 Worker，连接外部 PostgreSQL，不含 Redis，不加载演示数据。

## 首次部署

准备 Linux amd64 主机、Git、Docker Engine（启用 BuildKit）、Docker Compose v2.24+、Bash、OpenSSL 和 tar。宿主机无需安装 Go 或 Node。构建时需要访问 Docker Hub、Go 模块代理及校验服务、npm 仓库，或使用公司镜像代理。

在百度云 RDS 或自建 PostgreSQL 上创建专用空库，建议 PostgreSQL 16。使用可写主库内网地址，放行部署机出口 IP。数据库用户需要 CONNECT、public schema 的 USAGE 和 CREATE 权限，后续迁移使用同一用户。

```bash
git clone --depth 1 --single-branch --branch main https://github.com/1056604657/cmdb.git
cd cmdb
# 仅首次创建，已有配置时请保留
test -e .env.rds || install -m 600 deploy/postgres.env.example .env.rds
vi .env.rds
```

```dotenv
PGHOST=填写实际的内网连接域名
PGPORT=5432
PGDATABASE=cmdb
PGUSER=cmdb
PGPASSWORD=填写数据库密码
PGSSLMODE=verify-full
PGSSLROOTCERT=/etc/cmdb/rds-ca.pem
```

- 数据库地址不加协议、端口或路径，端口以实例为准。每行一个参数，等号后直接填写原值，不添加引号，密码中的 `$`、`#`、`=` 均保留。不要用 `source` 加载该文件。配置文件不会打包进镜像或提交到 Git。
- 使用 `verify-full` 时域名须匹配证书，CA 文件使用部署机绝对路径，容器内 UID 65532 需可读。如构建阶段需要公司 CA，可预先设置 `export CMDB_BUILD_CA=/绝对路径/ca-bundle.crt`。

```bash
bash company.sh init
bash company.sh ps
```

`init` 从当前 Git 提交构建镜像、校验镜像 ID、初始化数据库并启动服务。按提示设置 `ops` 初始密码（12–72 字节）。确认 `frontend`、`api`、`managed-worker` 都在运行。

默认仅监听服务器本机 [127.0.0.1:9361](http://127.0.0.1:9361/)。远程访问时，在个人电脑运行以下命令，保持 SSH 连接并打开上述地址。多人访问请配置公司 HTTPS 反向代理。

```bash
ssh -N -L 9361:127.0.0.1:9361 用户名@服务器
```

**单独加密备份** `.env.rds` 和 `.local/env/cmdb-company.env`。后者包含托管凭据的加密主密钥，丢失后无法解密已保存的 AK/SK。限制主机及 Docker 管理权限，禁止记录请求体或提交凭据、数据库备份和真实资产快照。

## 首次采集与验收

1. 用 `ops` 登录，进入 **系统管理 → 云账号管理 → 新增云账号**。填写账号别名、地域和只读 AK/SK。测试连接只检查该地域的 BCC/ECS 列表，确认账号后保存。同一账号可添加多个地域。
2. 在 **权限管理 → 账号授权** 为 `ops` 分配对应账号、地域的运维角色并保存。新地域需要单独授权，网页托管账号无需另启 Worker。
3. 在 **采集管理 → 立即采集** 查看每个产品的结果。平台自动尝试[已接入的接口](backend/collector/operations.json)。失败项可能保留上次数据，未调用不等于资源数为零。
4. 在 **资产台账** 按账号、地域和资源类型对账。先用 BCC 或 ECS 实例 ID 对照云控制台，抽查名称、IP、标签、规格及所属网络。总资源数包含规则、端点等子资源。
5. 在 **账号全景 → 采集核查** 检查失败、遗漏和未关联资源。账号级产品只在归属地域采集。打开 **全局架构** 查看入口和出口，进入单台主机的 **关系拓扑** 核对转发端口、网关、防火墙和安全组。候选路径和端口匹配不能证明实际可达。
6. 手动对账后再启用定时采集。**定时采集日报** 默认按北京时间显示昨天的执行结果。

## 成本中心

- 公司版使用已有托管 Worker 和外部 PostgreSQL。升级后执行正常迁移，已有角色不会自动扩权。在 **权限管理** 中为所需角色添加 `asset.read` 和 `cost.read`，按需添加明细与增减分析 `cost.detail`、导出 `cost.export`（同时需明细权限）、重新采集 `cost.sync`。同一云账号在所有已接入地域均需对应授权。管理员同样需要授权。新安装的运维角色已包含这些操作。
- 在 **云账号管理** 保存托管凭据后，系统自动按账号采集一次，地域不重复计费。需另行确认账单只读权限。百度云使用 ResourceMonthBill 的预付费和后付费账单、ResourceChargeItemBill 和 ShareBill，火山引擎使用 ListBillDetail 和 ListAmortizedCostBillDetail。仅使用命令行环境变量的独立资产 Worker 不采集账单。请确认公司允许将费用、账单标签和资源账号标识存入 CMDB。
- 首次请求本月和此前 13 个月。北京时间每日 02:00 更新本月、上月并重试失败任务。在 **成本中心 → 账单同步** 查看各账号和月份的成功时间、条数及错误，选取其他日期范围可逐月补采。重新采集同时更新普通账单与摊销账单。失败保留上次成功数据，缺失月份不做环比。本月数据尚未结账。
- 仅汇总人民币。应付、现金或实值、摊销分开统计。百度云对应 financePrice、cash、shareFinancePrice，火山引擎对应 PayableAmount、RealValue、DailyAmortizedPayableAmount。现金或实值不等同银行实付凭证。按百万分之一元入库。百度云后付费计费项仅在逐笔核对应付一致时替换月账单，现金按应付比例分摊。使用账单标签，未提供的标签不按当前资产倒填。
- 首次使用请先按云账号选择已结账月份，比较云控制台同口径总额、预付费、退款、优惠和摊销，抽查导出明细。集团代付请确认各接入凭据可见的账单范围没有重叠，平台不会跨凭据自动去重。增减说明显示同期计费变化，业务原因需结合资产变更核实。

### 成本优化与主机监控

在 **成本中心 → 成本优化** 查看当前有权访问的账号。需在账号的所有已接入地域具备资产、关系、费用总览和费用明细权限，管理监控还需 `cost.sync`。升级后请先完整采集一次资产。

- **闲置资源** 随资产清单采集更新，不需要开启监控。建议每天采集一次。未挂载云盘、未绑定 EIP、无后端负载均衡观察 7 天，同地域未找到源盘的快照观察 30 天。按首次至最近一次成功观测的时间计算，间隔超过 36 小时、关联条件消失或相关采集不完整会中断观察。只展示核查建议。保留的备份、跨地域复制、灾备和刚调整的配置需人工确认。费用仅展示上个自然月已成功同步且账号、地域、产品代码和资源 ID 匹配的应付金额，缺失时显示未匹配。
- **主机监控** 公司版默认关闭。在 **监控设置** 选取地域，百度云还需输入该账号的 BCM 用户 ID（不是账号别名或密钥），点击 **启用并采集**。使用已有托管凭据和 managed-worker，需有 BCM BatchGetMetricData 或火山引擎 CloudMonitor GetMetricData 读取权限。先确认云端 API 配额和费用。平台不会安装插件、开通云产品或更改机器。
- 每台 BCC / ECS 首次回查 14 天，以后每 24 小时更新，可手动刷新或停用。按小时均值保存 CPU、内存、网络收发及磁盘读写 IOPS，滚动保留约 30 天。P95 和峰值按小时均值统计，短时尖峰有可能被平滑。每项指标在最近 336 个完整小时中至少有 303 个样本才计入完整覆盖。缺口不补零，失败保留历史。停用不再发起新任务，历史按保留周期清理。
- 首次建议先启用一个地域，选取一台主机对照控制台相同时间范围和聚合周期。若缺指标，核对用户 ID、地域、监控只读权限、指标可用性和云端采集插件。网络指标遵循各自厂商单位。演示版只有合成数据。

### 规格建议与节省追踪

- 在监控设置中可额外开启 MySQL RDS 和 EIP 指标读取。请先确认厂商指标、权限和可能的调用费用。建议结合近 14 天的负载、峰值、采样覆盖及资产信息生成，需人工核对业务高峰、容灾和可购买规格。保护标签 `cmdb:optimize=exclude`、`env=dr` 或 `role=standby` 会排除建议。
- 处理建议需另授 `cost.optimize`。支持开始处理、完成、忽略 30 天、长期忽略和恢复。所有操作只记录在 CMDB。预计月节省按上个完整月匹配费用减去手工录入的合同目标月价计算，预付费使用分摊费用。无基准或无报价时不估算。
- 完成后的首个完整月起展示账单差额，核实节省需填写金额和依据，同一资源每月仅能登记一次。释放后无账单行时，需资产已归档且当月账号账单同步成功，再人工确认零费用。请先排除折扣和业务量变化。

### 预算与预警

账号所有地域需具备 `cost.read`，另授 `cost.budget` 可设置本月、下月预算和预警比例，预算填 0 取消。升级不会自动给普通角色增加写权限。页面显示近 12 个月预算与实际应付、阈值预警和超支情况，不外发通知。本月累计满 72 小时且账单在 36 小时内同步成功时，按已发生费用线性预测月末金额，一次性采购可能使预测偏高。

## 升级与回滚

暂停定时、等待采集完成，用 `git rev-parse HEAD` 记录旧提交号，记下项目名和端口，单独备份 `.env.rds` 及 `.local/env` 下的主密钥文件。手动创建的 Worker 需要单独停止并移除，例如 `docker stop cmdb-company-worker-1` 和 `docker rm cmdb-company-worker-1`。请保留旧镜像和原数据库。

**备份**　可执行 `bash company.sh stop` 后在 RDS 控制台制作快照，确认成功后再升级。也可以安装与服务器主版本一致的 PostgreSQL 客户端（pg_dump、pg_restore、psql）执行以下逻辑备份。备份命令会停止前端、API 和托管 Worker，主机也须能访问 RDS。备份数据按生产资产保护。

```bash
bash company.sh backup "$PWD/before.dump"
```

**升级**　确认备份可用后执行以下命令。升级后重新采集一次，刷新拓扑关系。托管 Worker 自动启动，手动 Worker 在核对后按需重建。数据库连接参数变更后也要重建服务。

```bash
git pull --ff-only origin main
bash company.sh build
bash company.sh upgrade
bash company.sh ps
```

**回滚**　停止新版和所有手动 Worker，切回支持外部 PG 的旧提交，准备独立恢复库。将 `.env.rds` 复制到 `.env.recovery`，权限设为 600，并修改为恢复库地址及库名。用 RDS 快照恢复到新实例时跳过 restore。逻辑恢复仅面向新建空库，要求绝对路径。恢复仅包含备份时的数据。

```bash
bash company.sh stop
git switch --detach 旧提交号
export COMPOSE_PROJECT_NAME=cmdb-recovery CMDB_PORT=9461
export CMDB_PG_FILE="$PWD/.env.recovery"
install -m 600 .local/env/cmdb-company.env .local/env/cmdb-recovery.env
bash company.sh build
bash company.sh restore "$PWD/before.dump"
bash company.sh upgrade
bash company.sh ps
```

## 可选部署方式

- **离线镜像**　构建机运行 `bash company.sh build` 和 `bash deploy/package.sh /绝对路径/新建空目录`。目标机解包后按[离线安装说明](deploy/README.md)校验并导入。
- **手动 Worker**　仅限未使用网页托管的账号。按登记结果运行 `bash company.sh worker 1 baidu/prod-main/bj`，按提示输入只读密钥。升级或恢复前单独停止并移除这些 Worker，核对后重建。
