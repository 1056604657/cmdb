-- Feasibility checks only. This disposable schema is not an application migration.
SET plpgsql.check_asserts = on;
CREATE TABLE asset (
    id int PRIMARY KEY,
    cloud text NOT NULL,
    account text NOT NULL,
    region text NOT NULL,
    kind text NOT NULL,
    external_id text NOT NULL,
    address inet,
    UNIQUE (cloud, account, region, kind, external_id)
);
INSERT INTO asset VALUES
    (1, 'baidu', 'acct-a', 'bj', 'instance', 'i-1', '10.0.1.7'),
    (2, 'baidu', 'acct-a', 'bj', 'eni', 'eni-1', '10.0.1.7'),
    (3, 'baidu', 'acct-a', 'bj', 'subnet', 's1', '10.0.1.0/24'),
    (4, 'baidu', 'acct-a', 'bj', 'vpc', 'v1', '10.0.0.0/16'),
    (5, 'baidu', 'acct-a', 'bj', 'dnat', 'n1/d1', NULL),
    (6, 'baidu', 'acct-a', 'bj', 'eip', 'e-1', '203.0.113.8'),
    (7, 'baidu', 'acct-a', 'bj', 'instance', 'i-2', '10.0.1.8'),
    (8, 'baidu', 'acct-b', 'bj', 'instance', 'i-1', '10.0.1.7');
INSERT INTO asset
SELECT 1000 + n, 'volc', 'acct-a', 'bj', 'instance', 'i-' || n,
       inet '10.0.1.6' + n
FROM generate_series(1, 500) AS n;

CREATE TABLE edge (
    src int REFERENCES asset,
    relation text,
    dst int REFERENCES asset,
    PRIMARY KEY (src, relation, dst)
);
INSERT INTO edge VALUES
    (1, 'attached', 2), (2, 'in_subnet', 3), (3, 'in_vpc', 4),
    (6, 'translated_by', 5), (5, 'targets', 2),
    (1, 'related', 8); -- Deliberately restricted neighbour.

-- Model a product whose current snapshot may change only after every page succeeds.
CREATE TEMP TABLE observed (
    run int, page int, instance_id text, PRIMARY KEY (run, page, instance_id)
);
INSERT INTO observed VALUES
    (1, 1, 'i-1'), (1, 2, 'i-2'), (2, 1, 'i-1'), (2, 1, 'i-1')
ON CONFLICT DO NOTHING;
CREATE TEMP VIEW published AS
    SELECT DISTINCT instance_id FROM observed WHERE run = (
        SELECT max(run) FROM (
            SELECT run FROM observed GROUP BY run
            HAVING array_agg(DISTINCT page ORDER BY page) = ARRAY[1, 2]
        ) complete
    );

DO $$
BEGIN
    ASSERT (SELECT count(*) = 500 FROM asset WHERE cloud = 'volc');
    ASSERT (SELECT count(*) = 3 FROM asset
            WHERE external_id = 'i-1' AND address = '10.0.1.7');
    ASSERT (SELECT count(*) = 3 FROM observed);
    ASSERT (SELECT array_agg(instance_id ORDER BY instance_id) = ARRAY['i-1','i-2']
            FROM published);
    RAISE NOTICE 'PASS  双云同 ID 与重叠 IP、重复页、缺页时保留上一完整快照';
END $$;

-- The same numeric example as docs/modules.md. Compare at a consistent grain.
CREATE TEMP TABLE bill (
    month int, item text, qty numeric, price numeric, PRIMARY KEY (month, item)
);
INSERT INTO bill VALUES
    (1, 'bandwidth', 100, 2), (2, 'bandwidth', 120, 2.5),
    (1, 'disk', 1, 30), (2, 'instance', 1, 80), (2, 'refund', 1, -10);
CREATE TEMP VIEW delta AS
SELECT item,
    CASE WHEN a.item IS NULL OR b.item IS NULL THEN 0 ELSE (b.qty-a.qty)*a.price END AS usage_delta,
    CASE WHEN a.item IS NULL OR b.item IS NULL THEN 0 ELSE b.qty*(b.price-a.price) END AS price_delta,
    CASE WHEN a.item IS NULL THEN b.qty*b.price
         WHEN b.item IS NULL THEN -a.qty*a.price ELSE 0 END AS one_sided
FROM (SELECT * FROM bill WHERE month=1) a
FULL JOIN (SELECT * FROM bill WHERE month=2) b USING (item);
DO $$
DECLARE
    total numeric;
BEGIN
    SELECT sum(qty * price * CASE WHEN month=2 THEN 1 ELSE -1 END) INTO total FROM bill;
    ASSERT total = 140;
    ASSERT (SELECT sum(usage_delta) = 40 AND sum(price_delta) = 60 AND
            sum(usage_delta + price_delta + one_sided) = total FROM delta);
    RAISE NOTICE 'PASS  成本月差额 +140 = 用量 +40、价格 +60、新增 +80、减少 -30、退款 -10';
END $$;

-- Execute the remaining checks as a non-owner. Policies here model one fixed lab scope.
CREATE ROLE lab_operator;
GRANT SELECT ON asset, edge TO lab_operator;
ALTER TABLE asset ENABLE ROW LEVEL SECURITY;
ALTER TABLE edge ENABLE ROW LEVEL SECURITY;
CREATE POLICY account_scope ON asset FOR SELECT TO lab_operator
    USING (cloud = 'baidu' AND account = 'acct-a' AND region = 'bj');
CREATE POLICY endpoints_visible ON edge FOR SELECT TO lab_operator
    USING (src IN (SELECT id FROM asset) AND dst IN (SELECT id FROM asset));
-- A mixed request must produce no targets, even if one machine is visible.
CREATE FUNCTION selected_hosts(requested int[]) RETURNS SETOF asset
LANGUAGE sql STABLE SECURITY INVOKER AS $$
    WITH visible AS (
        SELECT * FROM asset WHERE id = ANY(requested) AND kind = 'instance'
    )
    SELECT * FROM visible WHERE (SELECT count(*) FROM visible) = cardinality(requested);
$$;
SET ROLE lab_operator;

DO $$
BEGIN
    ASSERT (SELECT count(*) = 2 FROM asset WHERE kind = 'instance');
    ASSERT NOT EXISTS (SELECT FROM asset WHERE id IN (8, 1001));
    ASSERT NOT EXISTS (SELECT FROM edge WHERE dst = 8);
    ASSERT (SELECT count(*) = 5 FROM edge);
    ASSERT NOT EXISTS (SELECT FROM selected_hosts(ARRAY[1,8]));
    ASSERT NOT EXISTS (SELECT FROM selected_hosts(ARRAY[1,1001]));
    ASSERT (SELECT count(*) = 1 FROM selected_hosts(ARRAY[1]));
    ASSERT EXISTS (
        SELECT FROM edge nic
        JOIN edge subnet ON subnet.src = nic.dst AND subnet.relation = 'in_subnet'
        JOIN edge vpc ON vpc.src = subnet.dst AND vpc.relation = 'in_vpc'
        JOIN edge mapping ON mapping.dst = nic.dst AND mapping.relation = 'targets'
        JOIN edge eip ON eip.dst = mapping.src AND eip.relation = 'translated_by'
        WHERE nic.src = 1 AND nic.relation = 'attached' AND vpc.dst = 4 AND eip.src = 6
    );
    RAISE NOTICE 'PASS  受限角色能关联实例、网卡、子网、VPC、DNAT 与 EIP，无法看到越界节点和边';
    RAISE NOTICE 'PASS  批量选择混入越界主机时，整单不生成目标';
END $$;

-- Only this SELECT emits stdout. Ansible can consume JSON as YAML inventory.
SELECT json_build_object('all', json_build_object('hosts',
    json_object_agg('demo_web', json_build_object(
        'ansible_connection', 'local',
        'asset_key', concat_ws('/', cloud, account, region, kind, external_id)
    ))
)) FROM selected_hosts(ARRAY[1]);
