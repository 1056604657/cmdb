\set acct :client_id % 10
\set vm random(0, 99) * 50
WITH adjacent AS (
    SELECT rel, dst AS peer, 'out' AS direction FROM link WHERE account=:acct AND src=:vm
    UNION ALL
    SELECT rel, src AS peer, 'in' AS direction FROM link WHERE account=:acct AND dst=:vm
)
SELECT vm.name, vm.attributes, adj.direction, adj.rel, peer.kind, peer.name
FROM item vm CROSS JOIN adjacent adj
JOIN item peer ON peer.account=:acct AND peer.id=adj.peer
WHERE vm.account=:acct AND vm.id=:vm;
