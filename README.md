# CMDB 单机部署

适用于首次部署。准备 Linux x86_64、Git、Bash、OpenSSL、Docker Engine（启用 BuildKit）和外部 PostgreSQL 专用空库。数据库用户需有 `public` 的 `USAGE` 和 `CREATE` 权限。已有数据库请按[升级或迁移步骤](docs/independent.md#4-迁移升级和回滚)操作。

```bash
git clone --single-branch --branch main https://github.com/1056604657/cmdb.git
cd cmdb
install -m 600 deploy/postgres.env.example .env.rds
vi .env.rds
```

填写数据库地址、端口、库名、用户名、密码和 CA 证书路径。确认数据库已放行部署机 IP，然后启动前端、API 和采集 Worker。

```bash
bash deploy/build.sh cmdb
bash deploy/init-db.sh init
bash deploy/run.sh cmdb
bash deploy/run.sh managed-worker
```

在部署机访问 http://127.0.0.1:9361/，使用 `ops` 和初始化时设置的密码登录。团队访问请配置 HTTPS 反向代理。请加密备份 `.env.rds` 和 `.local/env/cmdb-company.env`。

[分机部署与 Ansible](docs/independent.md) · [Compose 部署](docs/compose.md) · [离线部署](docs/offline.md)
