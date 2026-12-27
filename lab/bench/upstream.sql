\set acct :client_id % 10
\set vm random(0, 99) * 50
-- Reverse from a VM through a server group and policy to the LB listener.
SELECT lb.name, l.src AS listener, p.src AS policy, g.src AS server_group, t.src AS member
FROM link t
JOIN link g ON g.account=t.account AND g.dst=t.src AND g.rel='includes'
JOIN link p ON p.account=g.account AND p.dst=g.src AND p.rel='forwards'
JOIN link l ON l.account=p.account AND l.dst=p.src AND l.rel='routes'
JOIN link b ON b.account=l.account AND b.dst=l.src AND b.rel='listens'
JOIN item lb ON lb.account=b.account AND lb.id=b.src
WHERE t.account=:acct AND t.dst=:vm AND t.rel='targets';
