# CMDB 部署

使用 Git 和 Docker 在服务器上构建镜像，连接外部 PostgreSQL。已有系统请先看[迁移与升级](docs/deployment.md#迁移与升级)。

## [单机部署](docs/deployment.md#单机部署)

前端、API、采集 Worker 和可选的 Ansible 执行器都运行在同一台机器上。

## [多机部署](docs/deployment.md#多机部署)

A 机运行前端和 API，B 机运行 Ansible。采集 Worker 可放在 A 机，也可单独部署到 C 机。
