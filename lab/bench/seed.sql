-- Read model for an isolated benchmark only, not an application migration.
CREATE TABLE item (
    account integer NOT NULL,
    id integer NOT NULL,
    kind text NOT NULL,
    name text NOT NULL,
    attributes jsonb NOT NULL,
    PRIMARY KEY (account, id)
);
CREATE INDEX item_by_kind ON item (account, kind, id);
CREATE TABLE link (
    account integer NOT NULL,
    src integer NOT NULL,
    dst integer NOT NULL,
    rel text NOT NULL,
    PRIMARY KEY (account, src, rel, dst),
    FOREIGN KEY (account, src) REFERENCES item,
    FOREIGN KEY (account, dst) REFERENCES item
);
CREATE INDEX link_reverse ON link (account, dst, rel, src);

-- Ten accounts, 100 groups of 50 nodes each. IDs repeat across accounts.
INSERT INTO item
SELECT a, i, coalesce((ARRAY['vm','eni','subnet','vpc','node','pool','cluster',
    'listener','policy','server_group','member','lb','ip_group','ip_member',
    'sg','ingress','egress','volume'])[1+i%50], 'aux'),
    format('acct-%s/resource-%s',a,i),
    jsonb_build_object('zone','zone-a','state','active','project',i/50,
                       'cloud',CASE WHEN a < 5 THEN 'baidu' ELSE 'volc' END)
FROM generate_series(0,9) a CROSS JOIN generate_series(0,4999) i;

-- Each group has 18 selected relationships plus 182 synthetic background edges.
INSERT INTO link
SELECT account,id+s,id+d,r FROM item
CROSS JOIN (VALUES (0,1,'has_eni'),(1,2,'in_subnet'),(2,3,'in_vpc'),
    (4,0,'runs_on'),(4,5,'in_pool'),(5,6,'in_cluster'),
    (11,7,'listens'),(7,8,'routes'),(8,9,'forwards'),(9,10,'includes'),
    (10,0,'targets'),(7,12,'default'),(12,13,'includes'),
    (1,14,'uses_sg'),(11,14,'uses_sg'),(14,15,'allows_in'),
    (14,16,'allows_out'),(0,17,'mounts')) t(s,d,r)
WHERE kind='vm';
INSERT INTO link
SELECT account,id,id-id%50+(id%50+n*7)%50,'aux'
FROM item CROSS JOIN generate_series(1,4) n
WHERE n<4 OR id%50 < 32;
ANALYZE item;
ANALYZE link;

DO $$
BEGIN
    ASSERT (SELECT count(*)=50000 FROM item);
    ASSERT (SELECT count(*)=1000 FROM item WHERE kind='vm');
    ASSERT (SELECT count(*)=200000 FROM link);
    ASSERT (SELECT count(*)=1000 FROM link WHERE rel='targets');
END $$;
CREATE ROLE bench_reader LOGIN;
GRANT SELECT ON item,link TO bench_reader;
