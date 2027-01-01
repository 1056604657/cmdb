import test from "node:test";
import assert from "node:assert/strict";
import { portReview } from "../src/portReview.ts";
import { networkModel } from "../src/network.ts";

const vm = { id: "vm", kind: "compute.instance", name: "web" };
const nic = { id: "nic", kind: "net.eni", name: "eth0" };
const nat = { id: "nat", kind: "net.nat", name: "egress" };
const guard = { id: "fw", kind: "policy.firewall", name: "edge" };
const rule = { id: "rule", kind: "policy.rule" };
function sample(policy) {
  return {
    ...vm,
    profiles: {
      mapping: { fields: { private_port: 8443, public_port: 443 } },
      rule: { fields: { direction: "ingress", ...policy } },
    },
    paths: [
      {
        title: "DNAT 候选",
        steps: [nat, { kind: "net.dnat", id: "mapping" }, nic, vm],
      },
      { title: "安全策略", steps: [vm, nic, rule] },
    ],
  };
}

test("review compares backend port, not listener, without claiming access", () => {
  assert.match(
    portReview(sample({ port_expr: "80,443" }))[0],
    /入口 443 → 目标 8443.*未见同端口规则/,
  );
  const note = portReview(
    sample({ start: 8400, end: 8500, action: "drop" }),
  )[0];
  assert.match(note, /存在同端口规则/);
  assert.doesNotMatch(note, /放行|允许|可达/);
});

test("exclude egress, other interfaces and incomplete policy pages", () => {
  assert.match(
    portReview(sample({ direction: "egress", port_expr: "8443" }))[0],
    /待核实/,
  );
  const asset = sample({ port_expr: "8443" });
  asset.paths[1].steps[1] = { ...nic, id: "other" };
  assert.match(portReview(asset)[0], /待核实/);
  asset.path_counts = { 安全策略: 14 };
  assert.match(portReview(asset)[0], /未加载完整/);
  assert.match(portReview(sample({ port_expr: "all" }))[0], /待核实/);
});

test("firewall protection remains separate from routes and deduplicates evidence", () => {
  const candidate = { title: "网关防护候选", steps: [vm, nic, nat, guard] };
  const confirmed = { ...candidate, title: "网关防护" };
  assert.equal(networkModel([candidate]).guards[0].candidate, true);
  for (const paths of [
    [candidate, confirmed],
    [confirmed, candidate],
  ]) {
    const model = networkModel(paths);
    assert.equal(model.guards.length, 1);
    assert.equal(model.guards[0].candidate, false);
    assert.deepEqual([...model.guards[0].labels], ["防护对象 · egress"]);
    assert.equal(model.routing.length, 0);
  }
});

test("embedded primary NIC remains on the host, separately attached ENI keeps its own subnet", () => {
  const host = {
    ...vm,
    product: "BCC",
    fields: {
      private_ip: "10.20.1.11",
      eni_refs: "primary",
      image_ref: "unlisted",
    },
    profiles: { nic: { native_id: "secondary" } },
  };
  const vpc = { kind: "net.vpc", id: "v" };
  const subnet = { kind: "net.subnet", id: "s" };
  const paths = [
    { title: "网络归属", steps: [vm, subnet, vpc] },
    { title: "网络归属", steps: [vm, nic, { ...subnet, id: "other" }, vpc] },
  ];
  const [primary, other] = networkModel(paths, host).roots[0].children;
  assert.equal(primary.children[0].node.note, "主网卡 · 10.20.1.11");
  assert.equal(other.children[0].node.id, nic.id);
  assert.ok(!other.children[0].primary);
  assert.equal(networkModel([], host).unplaced[0].node.id, vm.id);
  host.profiles.nic.native_id = "primary";
  const tree = networkModel(paths, host).roots[0];
  assert.ok(tree.children[1].children[0].primary);
  assert.equal(tree.children[0].children[0].node.note, undefined);
});

import {
  networkAdvice,
  policyAdvice,
  natAdvice,
} from "../src/networkAdvice.ts";
const explain = (f) => policyAdvice(f, "policy.rule", "这台服务器");
test("inbound target ports and outbound peers are never inverted", () => {
  const inbound = explain({
    direction: "Ingress",
    protocol: "tcp",
    action: "accept",
    source_ip: "10.1.1.1/32",
    source_port: "1024-65535",
    start: 80,
    end: 90,
  });
  assert.match(
    inbound.text,
    /允许 10.1.1.1 从 1024–65535 源端口 访问这台服务器的 TCP 80–90 端口/,
  );
  const out = explain({
    direction: "egress",
    protocol: "TCP",
    action: "DROP",
    destination_ip: "0.0.0.0/0",
    port_expr: "80,443",
  });
  assert.match(out.text, /拒绝 这台服务器 访问 任意 IPv4 地址.*TCP 80、443/);
  assert.doesNotMatch(out.text, /允许/);
  assert.match(
    explain({
      direction: "ingress",
      action: "allow",
      group_ref: "sg-1",
      protocol: "icmp",
    }).text,
    /安全组 sg-1.*不使用端口/,
  );
  assert.equal(
    explain({ action: "accept", direction: "?" }).direction,
    "unknown",
  );
  assert.equal(explain({ direction: "egress" }).state, "动作未明确");
});
test("host translation candidates are separate from security decisions", () => {
  const asset = sample({
    port_expr: "8443",
    protocol: "tcp",
    source_ip: "10.20.1.1",
  });
  asset.profiles.mapping.fields.private_ip = "10.20.1.11";
  asset.profiles.mapping.fields.public_ip = "192.0.2.1";
  const rows = networkAdvice(asset);
  assert.equal(rows.length, 2);
  assert.match(
    rows[1].text,
    /192.0.2.1的 443 端口.*10.20.1.11的 8443 端口.*待核实/,
  );
  assert.equal(rows[0].state, "动作未明确");
  assert.match(
    natAdvice(
      { source: "10.1.1.0/24", pool: ["203.0.113.1", "203.0.113.2"] },
      false,
      true,
    ),
    /10.1.1.0.*203.0.113.1、203.0.113.2.*路由/,
  );
  assert.deepEqual(networkAdvice({ ...asset, paused: true }), []);
  assert.deepEqual(networkAdvice({ ...asset, missing: 1 }), []);
});
test("retained actions, peer group references and next hops do not confer access", () => {
  const a = {
    ...rule,
    fields: { direction: "ingress", action: "allow", source_ip: "::/0" },
    field_meta: { action: { retained: true } },
  };
  assert.equal(networkAdvice(a)[0].state, "动作未明确");
  const group = { id: "other", kind: "policy.group", profiles: { rule: a } };
  assert.deepEqual(
    networkAdvice(group, [{ ...rule, relation: "引用安全组", out: false }]),
    [],
  );
  assert.deepEqual(
    networkAdvice({
      ...vm,
      paths: [
        {
          title: "路由配置",
          steps: [nic, { id: "rt", kind: "net.route" }, vm],
        },
      ],
    }),
    [],
  );
});
test("host and primary NIC describe one policy, other NICs remain distinct", () => {
  for (const product of ["BCC", "ECS"]) {
    const a = sample({ action: "allow", port_expr: "443" });
    a.product = product;
    a.fields =
      product === "BCC"
        ? { eni_refs: "eni-main" }
        : { primary_eni: "eni-main", eni_refs: ["eni-main", "eni-alt"] };
    a.profiles.nic = { native_id: "eni-main" };
    a.profiles.alt = { native_id: "eni-alt" };
    a.paths.push(
      { title: "安全策略", steps: [vm, rule] },
      {
        title: "安全策略",
        steps: [vm, { ...nic, id: "alt", name: "eth1" }, rule],
      },
    );
    const policies = networkAdvice(a).filter((r) => r.securityGroup);
    assert.equal(policies.length, 2);
    assert.ok(policies.some((r) => r.source.includes("eth1")));
  }
});
test("firewall in/out syntax preserves source, destination, action and port", () => {
  const f = {
    protocol: "TCP",
    source_ip: "10.0.0.8",
    destination_ip: "192.0.2.20",
    port_expr: "443",
  };
  for (const [direction, expected] of [
    ["in", "in"],
    ["OUT", "out"],
    ["Ingress", "in"],
    ["Outbound", "out"],
  ]) {
    const x = policyAdvice(
      { ...f, direction, action: "allow" },
      "policy.firewall_rule",
      "边界",
    );
    assert.equal(x.direction, expected);
    assert.match(x.text, /允许.*10.0.0.8.*访问.*192.0.2.20.*443/);
  }
  assert.equal(
    policyAdvice({ ...f, direction: "?" }, "policy.firewall_rule", "边界")
      .direction,
    "unknown",
  );
});
test("route details count a shared route once per subnet and next hop", () => {
  const table = { kind: "net.route_table", id: "table", name: "core" };
  const sub = { kind: "net.subnet", id: "s", name: "s" };
  const route = { kind: "net.route", id: "r" };
  const hops = [sub, table, route, nat];
  const a = {
    ...table,
    fields: {},
    profiles: {
      r: { fields: { source: "10.0.0.0/24", destination: "0.0.0.0/0" } },
    },
    paths: [
      [vm, nic, ...hops],
      hops,
      [...hops.slice(0, -1), { ...nat, id: "other" }],
      [{ ...sub, id: "s2" }, table, route, nat],
    ].map((steps) => ({ title: "路由配置", steps })),
  };
  const rows = networkAdvice(a);
  assert.equal(rows.length, 3);
  assert.match(rows[0].text, /10.0.0.0.*IPv4.*NAT 网关 egress/);
  assert.equal(rows[0].target.id, nat.id);
});
test("an ENI load balancer target must not show the host primary IP", () => {
  const lb = { kind: "lb.instance", id: "lb", name: "lb" };
  const a = {
    ...lb,
    fields: {},
    profiles: {
      vm: { fields: { private_ip: "10.1.1.10" } },
      nic: { fields: { primary_ip: "10.1.2.20" } },
      m: { fields: { port: 8443 } },
      l: { fields: { port: 443 } },
    },
    paths: [
      {
        title: "负载转发",
        steps: [
          lb,
          { kind: "lb.listener", id: "l" },
          { kind: "lb.member", id: "m" },
          nic,
          vm,
        ],
      },
    ],
  };
  const row = networkAdvice(a)[0];
  assert.match(row.text, /443.*web.*10.1.2.20.*8443/);
  assert.doesNotMatch(row.text, /10.1.1.10/);
  assert.equal(row.target.id, "vm");
});
