\set acct :client_id % 10
\set cursor random(0, 50) * 50
SELECT id, name, attributes->>'state' AS state
FROM item WHERE account=:acct AND kind='vm' AND id>=:cursor
ORDER BY id LIMIT 50;
