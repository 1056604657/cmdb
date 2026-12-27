\set acct :client_id % 10
\set vm random(0, 99) * 50
WITH RECURSIVE walk(id, depth) AS (
    SELECT :vm::integer, 0
    UNION
    SELECT e.dst, w.depth+1 FROM walk w
    JOIN link e ON e.account=:acct AND e.src=w.id WHERE w.depth<2
)
SELECT w.depth, i.id, i.kind, i.name
FROM walk w JOIN item i ON i.account=:acct AND i.id=w.id
LIMIT 200;
