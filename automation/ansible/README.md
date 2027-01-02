# 运维 Ansible 仓库

在 CMDB 的「系统管理 → GitLab 接入」选择本项目和受保护的 main 分支，子目录留空。同步后应只有「Linux 系统巡检」一个入口。CMDB 按页面选机动态生成 `cmdb_targets`，不需要在 Git 中维护服务器清单。

## 新增任务

- 每个可执行入口在 `playbooks/` 直属层新增一个 YAML 文件（catalog.yml 的 entry_dir 指定此目录，不递归），目标组用 `cmdb_targets`。可以直接加入 Git，也可以在 `catalog.yml` 的 playbooks 列表追加 path 和 title 设置中文名。合并后在 CMDB 同步目录，核对提交号和目标机器再执行。
- 多个入口复用的功能放到 `roles/<角色名>/`。在仓库根目录运行 `ansible-galaxy role init --offline --init-path roles nginx` 可创建标准角色。默认参数放 defaults，处理程序放 handlers，配置模板和静态文件随角色维护。Playbook 通过 roles 引用。
- `playbooks/tasks/` 存放可导入的任务列表，`playbooks/vars/` 存放按需加载的变量。用相对路径引用，例如 `vars_files: [vars/test.yml]`。共享模板和静态文件分别放在 `playbooks/templates/`、`playbooks/files/`。
- `playbooks/group_vars/all/` 只放所有入口通用的非敏感默认值。生产和测试变量分开存放并显式选择。仓库中不要放主机凭据、Token、私钥、真实清单或改变连接身份的变量。
- 自定义模块放在 `playbooks/library/`。自带 Collection 放在 `collections/ansible_collections/<namespace>/<name>/`。运行端不会自动安装额外依赖。根目录 ansible.cfg 供本地使用，CMDB 执行器独立配置角色和 Collection 路径。

## 本地验证

在 Linux 仓库根目录执行，使用 Python 3.12 和 OpenSSH 客户端。

```bash
python3.12 -m venv .venv
. .venv/bin/activate
python -m pip install -r requirements.txt
bash tests/smoke.sh
```

测试使用临时本机清单，只实际运行自带巡检。独立运行时复制 inventory.example.yml 为 inventory.local.yml，填写已核实主机，确认 SSH 信任和 ansible 用户登录后执行 `ansible-playbook -i inventory.local.yml playbooks/system-inspection.yml`。受管 Linux 需要 Python 3.9 或以上。

## 发布约束

- 保留 `playbooks/system-inspection.yml` 和 `playbooks/library/cmdb_system_inspection.py` 原始路径及内容。安全中心会校验两份文件的摘要，并调用执行器内配套版本。定制巡检请另建入口。同步新提交后核对绑定旧版本的巡检计划。
- CMDB 接受普通文件，不支持符号链接或子模块。归档压缩后不超过 16 MiB，解压后不超过 64 MiB。入口 YAML 不超过 2 MiB。
- 初始化脚本创建的 ansible 账号有免密 sudo。限制仓库写入和合并权限，审查变更后先在测试机验证。内置巡检不提权。
