import type { Asset } from "./api";
function contains(expr: string, port: number) {
  return expr.split(/[,，]/).some((part) => {
    const match = part.trim().match(/^(\d+)(?:[-:](\d+))?$/);
    return (
      !!match &&
      port >= Number(match[1]) &&
      port <= Number(match[2] || match[1])
    );
  });
}
// Compare configured numbers only. Source, protocol, priority, action and
// runtime reachability require independent evidence.
export function portReview(a: Asset) {
  if (a.kind !== "compute.instance") return [];
  const paths = a.paths || [];
  const fields = (id: string) => a.profiles?.[id]?.fields || {};
  const notes = new Set<string>();
  for (const path of paths) {
    if (!["负载转发", "DNAT 候选"].includes(path.title)) continue;
    const member = path.steps.find((s) =>
      ["lb.member", "lb.ip_member", "net.dnat"].includes(s.kind),
    );
    if (!member) continue;
    const target = fields(member.id);
    const port = Number(
      member.kind === "net.dnat" ? target.private_port : target.port,
    );
    if (!Number.isInteger(port) || port < 1 || port > 65535) continue;
    const nic = path.steps.find((s) => s.kind === "net.eni");
    const listener = path.steps.find((s) => s.kind === "lb.listener");
    const input = listener ? fields(listener.id).port : target.public_port;
    const title =
      path.title +
      " · " +
      (input ? "入口 " + input + " → " : "") +
      "目标 " +
      port;
    for (const name of ["安全策略", "子网策略"]) {
      const rules = new Set<string>();
      let unknown = false;
      for (const p of paths) {
        if (
          p.title !== name ||
          !p.steps.some((s) => s.id === a.id) ||
          (nic && !p.steps.some((s) => s.id === nic.id))
        )
          continue;
        const last = p.steps[p.steps.length - 1];
        if (!["policy.rule", "policy.acl_rule"].includes(last.kind)) continue;
        const f = fields(last.id);
        if (String(f.direction).toLowerCase() === "egress") continue;
        if (String(f.direction).toLowerCase() !== "ingress") {
          unknown = true;
          continue;
        }
        const raw = String(
          f.port_expr ||
            (f.start ? String(f.start) + (f.end ? "-" + f.end : "") : ""),
        );
        if (
          !raw ||
          !/^\d+(?:[-:]\d+)?(?:\s*[,，]\s*\d+(?:[-:]\d+)?)*$/.test(raw) ||
          raw === "0"
        )
          unknown = true;
        else rules.add(raw);
      }
      const partial =
        (a.path_counts?.[name] || 0) >
        paths.filter((p) => p.title === name).length;
      const status = partial
        ? "规则未加载完整"
        : Array.from(rules).some((r) => contains(r, port))
          ? "存在同端口规则"
          : unknown || !rules.size
            ? "入站端口范围待核实"
            : "未见同端口规则";
      notes.add(
        title +
          " · " +
          (name === "安全策略" ? "安全组" : "子网 ACL") +
          "入站 " +
          ([...rules].join("、") || "未知") +
          " · " +
          status,
      );
    }
  }
  return [...notes];
}
