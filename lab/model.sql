\set ON_ERROR_STOP on
SET plpgsql.check_asserts = on;
SET TIME ZONE 'UTC';
\i /tmp/model/schema.sql
\copy api_source FROM '/tmp/model/sources.csv' WITH (FORMAT csv, HEADER true)
\copy response_field FROM '/tmp/model/response-fields.csv' WITH (FORMAT csv, HEADER true)
\copy collection_plan FROM '/tmp/model/collection-plan.csv' WITH (FORMAT csv, HEADER true)
\copy field_map FROM '/tmp/model/field-map.csv' WITH (FORMAT csv, HEADER true)

DO $$
BEGIN
    ASSERT (SELECT count(*) FROM collection_plan)=(SELECT count(*) FROM api_source);
    ASSERT NOT EXISTS (
       SELECT FROM collection_plan p JOIN api_source a USING (source_id)
       CROSS JOIN LATERAL unnest(string_to_array(p.upstream,'|')) u(id)
       LEFT JOIN api_source parent ON parent.source_id=u.id AND parent.provider=a.provider
       WHERE u.id<>'-' AND parent.source_id IS NULL
    );
    ASSERT NOT EXISTS (
       WITH RECURSIVE reachable AS (
         SELECT source_id FROM collection_plan WHERE upstream='-'
         UNION
         SELECT p.source_id FROM reachable r JOIN collection_plan p
           ON r.source_id=ANY(string_to_array(p.upstream,'|'))
       )
       SELECT source_id FROM collection_plan EXCEPT SELECT source_id FROM reachable
    );
    ASSERT NOT EXISTS (
      SELECT FROM api_source a
      WHERE example_path_count <> (SELECT count(*) FROM response_field WHERE source_id=a.source_id)
    );
    ASSERT NOT EXISTS (
      SELECT FROM field_map m CROSS JOIN LATERAL
        (VALUES ('baidu',baidu_source,baidu_path),('volcengine',volc_source,volc_path)) x(v,s,p)
      JOIN api_source a ON a.source_id=s JOIN response_field f ON f.source_id=s AND f.json_path=p
      WHERE a.provider<>v OR f.handling IN ('exclude-value','envelope')
    );
    RAISE NOTICE 'PASS  source/path integrity: % APIs, % paths, % mappings',
      (SELECT count(*) FROM api_source),(SELECT count(*) FROM response_field),(SELECT count(*) FROM field_map);
END $$;

-- Deliberately identical identifiers and addresses. All values are synthetic.
INSERT INTO cloud_scope VALUES
 (1,'baidu','demo-a','bj'),(2,'volcengine','demo-a','cn-beijing'),
 (3,'baidu','demo-b','bj'),(4,'baidu','demo-a','gz');
CREATE TEMP TABLE sample (id int PRIMARY KEY, scope_id int, source_id text, body jsonb);
INSERT INTO sample VALUES
 (1,1,'blist','{"instances":[{"id":"i-1","name":"web-a","expireTime":"2030-02-01T00:00:00Z"}],"isTruncated":false}'),
 (2,1,'bdetail','{"instance":{"id":"i-1","name":"web-a","cpuCount":4,"memoryCapacityInGB":16,"osName":"demo","spec":"demo-bcc"}}'),
 (3,2,'vlist','{"Result":{"Instances":[{"InstanceId":"i-1","InstanceName":"web-b","Cpus":4,"MemorySize":16384,"OsName":"demo","InstanceTypeId":"demo-ecs"}]}}'),
 (4,1,'bccenodes','{"instancePage":{"instanceList":[{"spec":{"clusterID":"c-1","instanceGroupID":"p-1","cceInstanceID":"n-1","machineType":"BCC"},"status":{"machine":{"instanceID":"i-1"}}}]}}'),
 (5,2,'vnode','{"Result":{"Items":[{"ClusterId":"c-1","NodePoolId":"p-1","Id":"n-1","InstanceId":"i-1","IsVirtual":false},{"ClusterId":"c-1","Id":"n-2","IsVirtual":true}]}}'),
 (6,1,'benid','{"eniId":"eni-1","instanceId":"i-1","vpcId":"vpc-1","subnetId":"sub-1","securityGroupIds":["sg-1","sg-2"],"privateIpSet":[{"primary":true,"privateIpAddress":"10.0.1.7"},{"primary":false,"privateIpAddress":"10.0.1.8"}]}'),
 (7,2,'venil','{"Result":{"NetworkInterfaceSets":[{"NetworkInterfaceId":"eni-1","Attachment":{"InstanceId":"i-1"},"VpcId":"vpc-1","SubnetId":"sub-1","SecurityGroupIds":["sg-1","sg-2"],"PrivateIpSets":{"PrivateIpSet":[{"Primary":true,"PrivateIpAddress":"10.0.1.7"},{"Primary":false,"PrivateIpAddress":"10.0.1.8"}]}}]}}'),
 (8,1,'bip','{"memberList":[{"memberId":"m1","ip":"10.0.1.7","port":443},{"memberId":"m2","ip":"10.0.1.7","port":8443}]}');
INSERT INTO sample VALUES
 (10,1,'bvolume','{"volume":{"id":"d-1","diskSizeInGB":100,"attachments":[{"instanceId":"i-1","volumeId":"d-1","device":"/dev/vdb"}]}}'),
 (11,2,'vdisk','{"Result":{"Volumes":[{"VolumeId":"d-1","InstanceId":"i-1","Size":"100"},{"VolumeId":"d-2","Size":"80"}]}}'),
 (12,1,'bsg','{"securityGroups":[{"id":"sg-1","rules":[{"direction":"egress","protocol":"tcp","portRange":"80,443,8443"}]}]}'),
 (13,2,'vsg','{"Result":{"SecurityGroupId":"sg-1","Permissions":[{"Direction":"ingress","PortStart":443,"PortEnd":443,"Policy":"accept","Protocol":"TCP"}]}}'),
 (14,1,'bpolicy','{"policyList":[{"id":"p-10","groupType":"Server","appServerGroupId":"g-1","frontendPort":443}]}'),
 (15,1,'bmembers','{"backendServerList":[{"instanceId":"i-1","privateIp":"10.0.1.7","portList":[{"policyId":"p-10","backendPort":"8443"}]}]}'),
 (16,2,'vcrules','{"Result":{"Rules":[{"RuleId":"r1","ActionType":"Forward","ServerGroupId":"g-1"},{"RuleId":"r2","ActionType":"Redirect","ServerGroupId":"g-1"}]}}'),
 (17,2,'vcsgp','{"Result":{"ServerGroupId":"g-1","Type":"instance","Servers":[{"ServerId":"rs-1","Type":"eni","InstanceId":"eni-1","Port":8443},{"ServerId":"rs-2","Type":"ecs","InstanceId":"i-1","Port":8443}]}}');
INSERT INTO collection (batch_id,scope_id,provider,source_id,partition_key,run_key,observed_at,state,page_count)
SELECT id,scope_id,c.provider,source_id,'demo','r1','2026-01-01','complete',1
FROM sample JOIN cloud_scope c USING(scope_id);
INSERT INTO evidence(evidence_id,scope_id,batch_id,source_id,request_id,record_key,mapping_version)
SELECT id,scope_id,id,source_id,'req-'||id,'fixture-'||id,'v0.3' FROM sample;

-- Expand at object boundaries before interpreting a field or an array.
CREATE TEMP VIEW vm AS
 SELECT id,scope_id,source_id,j->>'id' AS native_id
 FROM sample CROSS JOIN LATERAL jsonb_array_elements(body->'instances') j WHERE source_id='blist'
 UNION ALL
 SELECT id,scope_id,source_id,j->>'InstanceId'
 FROM sample CROSS JOIN LATERAL jsonb_array_elements(body#>'{Result,Instances}') j WHERE source_id='vlist';
INSERT INTO resource(scope_id,kind,native_type,native_id,generation,first_seen)
SELECT scope_id,'compute.instance',CASE scope_id WHEN 1 THEN 'bcc.instance' ELSE 'ecs.instance' END,
       native_id,'g1','2026-01-01' FROM vm;
INSERT INTO resource(scope_id,kind,native_type,native_id,generation,first_seen)
SELECT i,'compute.instance','bcc.instance','i-1','g1','2026-01-01' FROM generate_series(3,4) i;

-- Each instance fixture contains exactly one VM. Scalar extraction uses the real map.
DO $$
BEGIN
    ASSERT (SELECT count(*)=2 FROM vm);
    ASSERT (SELECT count(*)=4 FROM resource WHERE native_id='i-1');
    ASSERT NOT EXISTS (SELECT FROM sample WHERE source_id IN ('blist','vlist')
      AND jsonb_array_length(coalesce(body->'instances',body#>'{Result,Instances}'))<>1);
END $$;
INSERT INTO fact(scope_id,resource_id,attribute,val,unit,source_id,source_path,evidence_id,effective)
SELECT r.scope_id,r.resource_id,m.attribute,v.value,
    CASE WHEN m.attribute='memory' THEN CASE s.scope_id WHEN 1 THEN 'GB' ELSE 'MiB' END END,
    s.source_id,k.path,s.id,tstzrange('2026-01-01',NULL,'[)')
FROM sample s
JOIN resource r ON r.scope_id=s.scope_id AND r.native_id=coalesce(
   s.body#>>'{instance,id}',s.body#>>'{instances,0,id}',s.body#>>'{Result,Instances,0,InstanceId}')
JOIN field_map m ON m.kind=r.kind AND s.source_id IN (m.baidu_source,m.volc_source)
CROSS JOIN LATERAL (SELECT CASE WHEN s.scope_id=1 THEN m.baidu_path ELSE m.volc_path END) k(path)
CROSS JOIN LATERAL (SELECT jsonb_path_query_first(s.body,
    ('$.'||replace(k.path,'[]','[*]'))::jsonpath)) v(value)
WHERE m.attribute IN ('name','vcpus','memory','os_name','sku','expires_at')
  AND v.value IS NOT NULL AND v.value<>'null'::jsonb;

CREATE TEMP VIEW nodes AS
SELECT scope_id,id,source_id,j#>>'{spec,clusterID}' cluster_id,j#>>'{spec,cceInstanceID}' node_id,
       CASE WHEN j#>>'{spec,machineType}'='BCC' THEN j#>>'{status,machine,instanceID}' END AS vm_id
FROM sample CROSS JOIN LATERAL jsonb_array_elements(body#>'{instancePage,instanceList}') j
WHERE source_id='bccenodes'
UNION ALL
SELECT scope_id,id,source_id,j->>'ClusterId',j->>'Id',
       CASE WHEN j->'IsVirtual'='false'::jsonb THEN j->>'InstanceId' END
FROM sample CROSS JOIN LATERAL jsonb_array_elements(body#>'{Result,Items}') j WHERE source_id='vnode';
INSERT INTO resource(scope_id,kind,native_type,parent_key,native_id,generation,first_seen)
SELECT scope_id,'k8s.node',CASE scope_id WHEN 1 THEN 'cce.node' ELSE 'vke.node' END,
    cluster_id,node_id,'g1','2026-01-01' FROM nodes;
INSERT INTO relation(scope_id,src,rel,dst,discriminator,source_id,evidence_id,effective)
SELECT n.scope_id,a.resource_id,'runs_on',b.resource_id,n.node_id,n.source_id,n.id,
       tstzrange('2026-01-01',NULL,'[)')
FROM nodes n JOIN resource a ON a.scope_id=n.scope_id AND a.kind='k8s.node'
    AND a.parent_key=n.cluster_id AND a.native_id=n.node_id
JOIN resource b ON b.scope_id=n.scope_id AND b.kind='compute.instance' AND b.native_id=n.vm_id;

-- Address rows and security-group memberships are independent sets.
CREATE TEMP VIEW nics AS
SELECT scope_id,body->>'eniId' eni,body->>'instanceId' vm_id,body->'privateIpSet' ips,body->'securityGroupIds' groups
FROM sample WHERE source_id='benid'
UNION ALL
SELECT scope_id,j->>'NetworkInterfaceId',j#>>'{Attachment,InstanceId}',
       j#>'{PrivateIpSets,PrivateIpSet}',j->'SecurityGroupIds'
FROM sample CROSS JOIN LATERAL jsonb_array_elements(body#>'{Result,NetworkInterfaceSets}') j
WHERE source_id='venil';
CREATE TEMP VIEW addresses AS
SELECT scope_id,eni,coalesce(ip->>'privateIpAddress',ip->>'PrivateIpAddress')::inet addr,
       coalesce(ip->'primary',ip->'Primary')='true'::jsonb is_primary
FROM nics CROSS JOIN LATERAL jsonb_array_elements(ips) ip;
INSERT INTO resource(scope_id,kind,native_type,parent_key,native_id,generation,first_seen)
SELECT scope_id,'lb.ip_member','appblb.ip_member','lb-1/group-1',m->>'memberId','g1','2026-01-01'
FROM sample CROSS JOIN LATERAL jsonb_array_elements(body->'memberList') m WHERE source_id='bip';
INSERT INTO unresolved_reference(scope_id,src,rel,expected_kind,lookup_key,reason,source_id,evidence_id)
SELECT s.scope_id,r.resource_id,'targets','net.eni',jsonb_build_object('ip',m->>'ip','port',m->'port'),
       'ambiguous',s.source_id,s.id
FROM sample s CROSS JOIN LATERAL jsonb_array_elements(body->'memberList') m
JOIN resource r ON r.scope_id=s.scope_id AND r.native_id=m->>'memberId' AND r.parent_key='lb-1/group-1'
WHERE source_id='bip';

-- A partial refresh is observable but cannot replace successful evidence.
INSERT INTO collection(batch_id,scope_id,provider,source_id,partition_key,run_key,observed_at,state,page_count)
VALUES (9,1,'baidu','bdetail','demo','r2','2026-01-02','partial',1);
DO $$
BEGIN
    ASSERT (SELECT count(*)=2 FROM current_field WHERE attribute='vcpus' AND val='4'::jsonb);
    ASSERT EXISTS(SELECT FROM current_field WHERE attribute='memory' AND val='16'::jsonb
        AND unit='GB' AND latest_state='partial' AND scope_id=1);
    ASSERT EXISTS(SELECT FROM current_field WHERE attribute='memory' AND val='16384'::jsonb
        AND unit='MiB' AND latest_state='complete' AND scope_id=2);
    ASSERT EXISTS(SELECT FROM current_field WHERE attribute='expires_at' AND source_id='blist'
        AND latest_state='complete' AND scope_id=1);
    ASSERT (SELECT count(*)=2 FROM relation WHERE rel='runs_on');
    ASSERT (SELECT count(*)=3 FROM resource WHERE kind='k8s.node');
    ASSERT NOT EXISTS(SELECT FROM relation e JOIN resource r ON e.src=r.resource_id WHERE r.native_id='n-2');
    ASSERT (SELECT count(*)=4 AND count(*) FILTER(WHERE is_primary)=2 FROM addresses);
    ASSERT (SELECT count(*)=4 FROM nics CROSS JOIN LATERAL jsonb_array_elements(groups));
    ASSERT (SELECT count(DISTINCT lookup_key->'port')=2 FROM unresolved_reference);
    RAISE NOTICE 'PASS  same-ID isolation, list/detail merge, original units, CCE/VKE node identity, virtual node, ENI arrays and unresolved LB ports';

    BEGIN
        INSERT INTO evidence(evidence_id,scope_id,batch_id,source_id,request_id,record_key,mapping_version)
        VALUES (9,1,9,'bdetail','late','i-1','v0.3');
        RAISE EXCEPTION 'partial evidence published';
    EXCEPTION WHEN foreign_key_violation THEN NULL; END;
    BEGIN
        INSERT INTO relation(scope_id,src,rel,dst,discriminator,source_id,evidence_id,effective)
        SELECT a.scope_id,a.resource_id,'runs_on',b.resource_id,'invalid','bccenodes',4,
               tstzrange('2026-01-01',NULL,'[)')
        FROM resource a CROSS JOIN resource b WHERE a.scope_id=1 AND a.native_id='n-1'
          AND b.scope_id=2 AND b.native_id='i-1';
        RAISE EXCEPTION 'cross-scope link accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL; END;
    BEGIN
        INSERT INTO fact SELECT * FROM fact LIMIT 1;
        RAISE EXCEPTION 'overlap accepted';
    EXCEPTION WHEN exclusion_violation OR unique_violation THEN NULL; END;
    BEGIN
        INSERT INTO fact(scope_id,resource_id,attribute,val,source_id,source_path,evidence_id,effective)
        SELECT scope_id,resource_id,'invalid','true'::jsonb,'vnode','Result.Items[].PreScript',5,
               tstzrange('2026-01-01',NULL,'[)')
        FROM resource WHERE native_id='n-1' AND scope_id=2;
        RAISE EXCEPTION 'excluded field accepted';
    EXCEPTION WHEN check_violation THEN NULL; END;
    RAISE NOTICE 'PASS  partial evidence, cross-scope link, overlapping fact and excluded script rejected';
END $$;

-- Contract checks on selected payloads. The two LB calls share a request parent.
CREATE TEMP VIEW disks AS
  SELECT scope_id,body#>>'{volume,id}' disk_id, (body#>>'{volume,diskSizeInGB}')::int capacity,
      'GB' unit, a->>'instanceId' vm_id FROM sample
  LEFT JOIN LATERAL jsonb_array_elements(body#>'{volume,attachments}') a ON true
  WHERE source_id='bvolume'
  UNION ALL
  SELECT scope_id,v->>'VolumeId',(v->>'Size')::int,'GiB',v->>'InstanceId'
  FROM sample CROSS JOIN LATERAL jsonb_array_elements(body#>'{Result,Volumes}') v
  WHERE source_id='vdisk';
CREATE TEMP VIEW forwarding AS
  SELECT p.scope_id,rule->>'id' route, 'compute.instance' kind, m->>'instanceId' target,
    (port->>'backendPort')::int dest_port
  FROM sample p JOIN sample s USING(scope_id)
  CROSS JOIN LATERAL jsonb_array_elements(p.body->'policyList') rule
  CROSS JOIN LATERAL jsonb_array_elements(s.body->'backendServerList') m
  CROSS JOIN LATERAL jsonb_array_elements(m->'portList') port
  WHERE p.source_id='bpolicy' AND s.source_id='bmembers'
    AND rule->>'appServerGroupId'='g-1' AND rule->>'groupType'='Server'
    AND rule->>'id'=port->>'policyId'
  UNION ALL
  SELECT p.scope_id,rule->>'RuleId',
    CASE m->>'Type' WHEN 'ecs' THEN 'compute.instance' WHEN 'eni' THEN 'net.eni' END,
    m->>'InstanceId',(m->>'Port')::int
  FROM sample p JOIN sample s USING(scope_id)
  CROSS JOIN LATERAL jsonb_array_elements(p.body#>'{Result,Rules}') rule
  CROSS JOIN LATERAL jsonb_array_elements(s.body#>'{Result,Servers}') m
  WHERE p.source_id='vcrules' AND s.source_id='vcsgp' AND rule->>'ActionType'='Forward'
    AND rule->>'ServerGroupId'=s.body#>>'{Result,ServerGroupId}';

DO $$
BEGIN
    ASSERT (SELECT count(*)=2 AND count(DISTINCT unit)=2 FROM disks JOIN vm
      ON disks.scope_id=vm.scope_id AND disks.vm_id=vm.native_id WHERE capacity=100);
    ASSERT EXISTS(SELECT FROM disks WHERE disk_id='d-2' AND vm_id IS NULL);
    ASSERT EXISTS(SELECT FROM sample WHERE source_id='bsg'
       AND body#>>'{securityGroups,0,rules,0,direction}'='egress'
       AND string_to_array(body#>>'{securityGroups,0,rules,0,portRange}',',')::int[]=ARRAY[80,443,8443]);
    ASSERT EXISTS(SELECT FROM sample WHERE source_id='vsg'
       AND body#>>'{Result,Permissions,0,Direction}'='ingress'
       AND body#>>'{Result,Permissions,0,Policy}'='accept');
    ASSERT (SELECT count(*)=3 AND bool_and(dest_port=8443) FROM forwarding);
    ASSERT (SELECT count(*)=2 FROM forwarding WHERE kind='compute.instance' AND target='i-1');
    ASSERT EXISTS(SELECT FROM forwarding WHERE kind='net.eni' AND target='eni-1');
    ASSERT NOT EXISTS(SELECT FROM forwarding WHERE route='r2');
    RAISE NOTICE 'PASS  disk units and unattached volumes, policy directions, member target types and redirect filtering';
END $$;
