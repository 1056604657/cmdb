import { kinds } from "./labels";

// 同一类型只提交一个 kind。不同产品名按百度云、火山云排序，共用名称只列一次。
const loadBalancers = "BLB / CLB / ALB / NLB";
const aliases: Record<string, string> = {
  "storage.bucket": "BOS / TOS",
  "policy.boundary": "CFW",
  "policy.firewall": "CFW",
  "policy.firewall_rule": "CFW",
  "net.circuit": "ET / DC",
  "net.interface": "ET / DC VIF",
  "net.dc_gateway": "DC Gateway",
  "net.peer": "PeerConn",
  "net.cen": "CEN",
  "net.cen_attachment": "CEN",
  "compute.scaling": "AS",
  "compute.scaling_member": "AS",
  "storage.fs": "CFS / NAS / EFS",
  "storage.mount": "CFS / NAS / EFS",
  "log.project": "BLS / TLS",
  "log.topic": "BLS / TLS",
  "compute.function": "CFC / veFaaS",
  "config.parameters": "Parameters",
  "config.backup": "Backup Policy",
  "data.database": "RDS",
  "data.cache": "SCS / Redis",
  "data.node": "Node",
  "data.endpoint": "Endpoint",
  "dns.zone": "DNS",
  "dns.record": "DNS",
  "compute.instance": "BCC / ECS",
  "image.machine": "BCC / ECS",
  "spec.instance": "BCC / ECS",
  "net.route_table": "VPC",
  "net.route": "VPC",
  "policy.enterprise": "ESG",
  "lb.health": loadBalancers,
  "storage.disk": "CDS / EBS",
  "storage.snapshot": "CDS / EBS",
  "k8s.cluster": "CCE / VKE",
  "k8s.node": "CCE / VKE",
  "k8s.pool": "CCE / VKE",
  "net.vpc": "VPC",
  "net.subnet": "VPC Subnet",
  "net.eni": "ENI",
  "net.eip": "EIP",
  "policy.group": "SG",
  "policy.rule": "SG / ESG",
  "lb.instance": loadBalancers,
  "lb.listener": loadBalancers,
  "lb.group": loadBalancers,
  "lb.ip_group": "BLB",
  "lb.member": loadBalancers,
  "lb.ip_member": "BLB",
  "lb.rule": "BLB / CLB / ALB",
};

// CDN、WAF、NAT 等已有英文名称的选项直接沿用，避免重复。
export const ledgerKinds = Object.entries(kinds).map(([kind, name]) => {
  const label = kind === "data.cache" ? "缓存数据库" : name;
  return {
    kind,
    label: aliases[kind] ? `${label}（${aliases[kind]}）` : label,
  };
});
