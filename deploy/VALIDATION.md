# 公司版 v0.13.1 验收记录

应用源提交 532e0bfd311ab16ed00d15f8118ffedbd8d7d044。交付包校验值见 cmdb-company.sha256，重新构建请重新计算。部署测试只解压离线包，同一 Linux amd64 Docker 引擎上使用全新 Compose 项目和数据卷，四个镜像经 docker image load 和镜像 ID 校验，无源码参与部署。

- 公司 API 的 CMDB_DEMO=0，资产和演示范围均为零。真实浏览器首次登录，登记模拟范围，给 ops 分配运维权限，保存后无需刷新即可进入采集管理。
- 合成占位凭据仅用于本地绑定。Worker 执行 docker restart 后保持 running 和 unless-stopped，数据库保留单一绑定。没有触发云端请求或整机重启。
- 停止应用后 pg_dump，执行同版本 upgrade 演练幂等迁移和容器重建。独立项目 cmdb-recovery 用空库 pg_restore，再次启动后在两个端口分别验证原账号登录、范围及权限。没有进行跨大版本迁移或实际生产数据恢复。
