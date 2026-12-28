# 公司版离线安装 · 外部 PostgreSQL

适用于 Linux amd64、Docker Engine、Compose v2.24+、Bash、OpenSSL 和 sha256sum。解包到独立目录，核对 REVISION 和 images.lock。本包只包含前后端与 Redis，数据库独立维护。

在 RDS 或自建 PostgreSQL 上准备专用空库和具备 public schema 建表、迁移权限的数据库用户。放行部署机出口 IP。配置文件逐行填写原文，不要加引号或执行 source。推荐启用 verify-full，使用与证书匹配的域名，PGSSLROOTCERT 为部署机上容器可读的 CA 证书绝对路径。仅经批准的无 TLS 环境使用 disable。

```bash
bash company.sh load
test -e .env.rds || install -m 600 postgres.env.example .env.rds
vi .env.rds
bash company.sh init
bash company.sh ps
```

通过 http://127.0.0.1:9361/ 或 SSH 隧道登录 ops。云账号管理中登记只读凭据，权限管理中按地域分配运维角色，采集管理中手动核验。托管 Worker 自动启动。

单独备份 .local/cmdb-company.env 中的主密钥与 .env.rds。升级前停止手动 Worker、暂停采集，使用 RDS 快照或在装有与服务器同主版本的 PostgreSQL 客户端的主机运行 `bash company.sh backup "$PWD/before.dump"`。将两个配置文件保留权限复制到新目录，执行 load 和 upgrade。回滚时先停止服务，旧版本需支持外部 PG，使用独立项目名和独立恢复库，保留原主密钥。逻辑恢复先将 .env.rds 指向空库，执行 `bash company.sh restore /绝对路径/before.dump` 再 upgrade。RDS 快照已恢复时跳过 restore。禁止把密钥、环境文件和备份加入发布包。
