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
    ...vm, product: "BCC",
    fields: { private_ip: "10.20.1.11", eni_refs: "primary", image_ref: "unlisted" },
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
