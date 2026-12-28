# CMDB v0.14 双云资产演示

下载 [离线演示](cmdb-v0.14.html)，按 Ctrl+K 搜索 bj-orders-mysql、cn-orders-postgres、bj-orders-redis、db.example.com，在详情查看节点、连接端点和解析候选。共 142 个合成对象，无需凭据。

# CMDB v0.13 双云资产演示

下载 [cmdb-v0.13.html](cmdb-v0.13.html) 后在本地浏览器打开。116 个对象均为模拟数据，离线版仅供只读体验。按 Ctrl+K 输入 `bj-api-gateway-01` 打开完整详情，或搜索 `gateway-public`、`web-access`、`data-egress`。[查看验收步骤与关系判定依据](../asset-0.13.md)

![主机详情](detail13.png)
![入口与转发](entry13.png)
![路由与出口](route13.png)
![负载均衡详情](blb13.png)
![安全组详情](policy13.png)
![业务依赖](services13.png)

---

# CMDB v0.10 管理员演示

下载 [cmdb-v0.10.html](cmdb-v0.10.html) 后用 Chrome 或 Edge 打开。离线版只读。可从资产详情查看关系拓扑，在「系统管理 → 权限管理」查看模拟用户、用户组、角色与授权。

![账号筛选](account10.png)
![用户管理](users10.png)
![角色权限](roles10.png)
![账号授权](grants10.png)

---

# CMDB v0.9 离线演示

[下载单文件演示](https://github.com/1056604657/cmdb/raw/refs/heads/feat/asset-atlas/docs/demo/cmdb-v0.9.html) · [验收路线](../release-0.9.md)

登录有仓库权限的账号，下载 [HTML 文件](cmdb-v0.9.html) 后用 Chrome 或 Edge 打开。内含 116 个模拟对象，离线只读。

![账号全景](atlas9.png)
![业务视图](business9.png)
![采集核查](coverage9.png)
![路由与出口](routes9.png)
![负载均衡健康状态](health9.png)

---

# CMDB v0.8 离线演示

本页图片可以直接查看。演示包含 85 个模拟资产，无需云账号或测试服务器。

[下载离线演示 HTML](https://github.com/1056604657/cmdb/raw/refs/heads/feat/asset-explorer/docs/demo/cmdb-v0.8.html)

也可以在本目录打开 [cmdb-v0.8.html](cmdb-v0.8.html)，点击右上角的 **Download raw file** 下载文件，在电脑上用 Chrome 或 Edge 打开。若看到代码，请先保存文件，再从下载目录双击打开。离线版只读，实际采集需要部署服务。

## 全局搜索

输入 `service=api-gateway`，查看分别来自百度云和火山引擎的两台服务器。

![全局搜索](search8.png)

## 资产预览

选择 bj-api-gateway-01，在右侧查看详情和关联资源。

![资产预览](preview8.png)

## 影响分析

点击影响分析，查看直接和间接引用，点击关联资源可逐级跳转。

![影响分析](impact8.png)

## 负载均衡分支

![负载均衡配置路径](lb6.png)

## NAT 跳转和返回

![网关与服务器](nat7.png)

## 安全组规则

![安全策略](sg6.png)

## 采集管理

![手动采集与定时计划](sync7.png)
