package main

// Keep graph identity independent of the evidence used to resolve an edge.
// Old snapshots without provenance remain readable after migration.
type Evidence struct {
	Basis     string `json:"basis,omitempty"`
	API       string `json:"api,omitempty"`
	FieldPath string `json:"field_path,omitempty"`
}
type observedEdge struct {
	Edge
	Evidence
}

func (observedEdge) TableName() string { return "edges" }

var references = map[string][]string{
	"挂载文件系统": {"fs_ref"}, "所属日志项目": {"log_project_ref"},
	"伸缩主机": {"instance_ref"}, "关联负载均衡": {"lb_refs"},
	"边界实例": {"native_id"}, "绑定防火墙": {"firewall_ref"},
	"所属专线": {"circuit_ref"}, "接入专线网关": {"gateway_ref", "native_id"}, "所属云企业网": {"cen_ref"}, "接入私有网络": {"native_id"},
	"保护网关": {"nat_ref"}, "使用证书": {"cert_ref", "cert_refs", "certs"}, "防护负载均衡": {"lb_refs"}, "回源存储桶": {"bucket_refs"},
	"所属网络": {"vpc_ref"}, "所属子网": {"subnet_ref"}, "所属集群": {"cluster_ref"},
	"绑定安全组": {"groups", "securityGroupIds"}, "绑定企业安全组": {"enterpriseSecurityGroupIds"},
	"使用镜像": {"image_ref"}, "使用规格": {"sku"}, "挂载网卡": {"attached_nics", "eni_refs"},
	"挂载主机": {"instance_ref"}, "挂载云盘": {"volume_refs"}, "源快照": {"source_snapshot"}, "源云盘": {"volume_ref"},
	"使用路由表": {"table_ref"}, "绑定网络 ACL": {"acl_ref"}, "下一跳": {"hop_id"},
	"绑定对象": {"attached_id"}, "关联网卡公网地址": {"eip_ref"}, "绑定公网 IP": {"eip_ref"},
	"所属节点池": {"pool_ref"}, "节点池成员": {"node_ids"}, "运行于": {"instance_ref"},
	"引用安全组": {"group_ref"}, "目的安全组": {"destination_group"}, "源实例": {"source_instance"},
	"所属负载均衡": {"lb_ref", "lb_refs"}, "默认服务器组": {"group_ref"},
	"后端主机": {"target_ref", "native_id"}, "后端网卡": {"target_ref"},
	"检查成员": {"member_ref", "native_id"}, "转发至": {"group_ref", "forward_groups", "ip_group_ref"},
}

func matches(r Resource, k, id string) bool {
	if id == "" || r.Sources[k]["retained"] == true {
		return false
	}
	if xs, ok := r.Fields[k].([]any); ok {
		for _, v := range xs {
			if txt(v) == id {
				return true
			}
		}
		return false
	}
	return txt(r.Fields[k]) == id
}
func evidenceFor(a, b Resource, rel string) Evidence {
	source := func(r Resource, k, basis string) Evidence {
		s := r.Sources[k]
		if s["retained"] == true || s["api"] == nil {
			return Evidence{Basis: basis}
		}
		return Evidence{basis, txt(s["api"]), txt(s["path"])}
	}
	if b.Kind == "compute.instance" && (rel == "后端主机" || rel == "绑定对象") {
		k := "attached_id"
		if rel == "后端主机" {
			k = "target_ref"
		}
		id := fresh(&b, "primary_eni")
		if b.Product == "BCC" {
			id = fresh(&b, "eni_refs")
		}
		if id != b.Native && matches(a, k, id) {
			return source(a, k, "实例主网卡 ID")
		}
	}
	if rel == "所属日志项目" && a.Product == "BLS" {
		return source(a, "log_project", "项目名称匹配")
	}
	if rel == "配置日志集" {
		return source(a, "log_store", "日志集名称匹配")
	}
	for _, k := range references[rel] {
		if !matches(a, k, b.Native) {
			continue
		}
		basis := "资源 ID"
		switch rel {
		case "挂载主机":
			if a.Kind == "net.eni" && (matches(b, "eni_refs", a.Native) || matches(b, "attached_nics", a.Native)) || a.Kind == "storage.disk" && matches(b, "volume_refs", a.Native) {
				basis = "两端一致"
			}
		case "挂载网卡", "挂载云盘":
			if matches(b, "instance_ref", a.Native) {
				basis = "两端一致"
			}
		case "节点池成员":
			if matches(b, "pool_ref", a.Native) {
				basis = "两端一致"
			}
		case "所属节点池":
			if matches(b, "node_ids", a.Native) {
				basis = "两端一致"
			}
		}
		return source(a, k, basis)
	}
	if rel == "使用路由表" && matches(b, "subnet_ids", a.Native) {
		return source(b, "subnet_ids", "反向引用")
	}
	// The parent ID was passed to a scoped API, not returned in a child field.
	if ownedBy(a.Kind, rel) || rel == "所属负载均衡" || rel == "所属专线" {
		return source(a, "native_id", "父级查询")
	}
	return Evidence{Basis: "采集关联"}
}
func (e *Evidence) redact() { e.API = ""; e.FieldPath = "" }
