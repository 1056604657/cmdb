package collector

import (
	"regexp"
	"sort"
	"strings"
)

// Independent release groups keep a missing settings permission from blocking
// the parent instance inventory or its sibling policy/parameter requests.
type settingSpec struct{ op, owner, dependency string }

var settings = []settingSpec{
	{"brdsparams", "RDS", "rds"}, {"bredisparams", "SCS", "redis"}, {"bredisbackup", "SCS", "redis"}, {"bmongobackup", "Baidu MongoDB", "mongo"},
	{"vrdsparams", "RDS MySQL", "rds"}, {"vrdsbackup", "RDS MySQL", "rds"}, {"vpgparams", "RDS PostgreSQL", "postgres"}, {"vpgbackup", "RDS PostgreSQL", "postgres"},
	{"vredisparams", "Redis", "redis"}, {"vredisbackup", "Redis", "redis"}, {"vmongoparams", "Volcengine MongoDB", "mongo"}, {"vmongobackup", "Volcengine MongoDB", "mongo"}, {"vrabbitparams", "RabbitMQ", "rabbit"},
}

func (s settingSpec) product() string {
	if strings.HasSuffix(s.op, "backup") {
		return s.owner + " Backup"
	}
	return s.owner + " Parameters"
}
func init() {
	for _, s := range settings {
		extraInventory[s.product()] = s.op
	}
}
func (r *reader) settingsFor(enabled map[string]bool) {
	parents := r.ofKind("data.database", "data.cache", "data.mongodb", "mq.rabbit")
	for _, s := range settings {
		if Ops[s.op].Provider != r.provider || enabled != nil && !enabled[s.dependency] {
			continue
		}
		r.group(s.op, Ops[s.op].Label, func() {
			r.require(s.dependency)
			for _, owner := range parents {
				if owner.Product != s.owner {
					continue
				}
				arg := "InstanceId"
				if r.provider == "baidu" {
					arg = "instanceId"
				}
				rows := r.rows(s.op, M{arg: owner.ID()})
				backup := strings.HasSuffix(s.op, "backup")
				kind, label := "config.parameters", "参数配置"
				if backup {
					kind, label = "config.backup", "备份策略"
				}
				a := item(kind, s.product(), owner.Key())
				// The scoped query uses the parent's id, even where the API does not echo it.
				a.set(s.op, "native_id", arg, owner.ID())
				a.Fields["name"] = owner.ID() + " · " + label
				a.link("配置所属实例", owner.Kind, owner.Parent, owner.ID())
				if backup {
					check(len(rows) == 1)
					a.read(s.op, rows[0], policyFields[s.op]...)
					check(len(a.Sources) > 1)
				} else {
					collectParameters(a, s.op, rows)
				}
				r.add(a)
			}
		})
	}
}

var policyFields = map[string][]string{
	"bredisbackup": {"backup_days=backupDays", "backup_time=backupTime", "retention_days=expireDay", "backup_encrypted=isEncrypt", "frequent_backup=highFreqBackupEnable"},
	"bmongobackup": {"auto_backup=autoBackupEnable", "backup_days=preferredBackupPeriod", "backup_time=preferredBackupTime", "retention_days=backupRetentionPeriod", "backup_method=backupMethod", "incremental_backup=enableIncrementBackup"},
	"vrdsbackup":   {"backup_days=DataFullBackupPeriods", "backup_time=DataFullBackupTime", "retention_days=DataBackupRetentionDay", "backup_encrypted=DataBackupEncryptionEnabled", "log_backup_days=LogBackupRetentionDay", "incremental_backup=HourlyIncrBackupEnable"},
	"vpgbackup":    {"backup_days=FullBackupPeriod", "backup_time=FullBackupTime", "retention_days=BackupRetentionPeriod", "incremental_backup=HourlyIncrBackupEnable"},
	"vredisbackup": {"backup_days=Period", "backup_hour=BackupHour", "auto_backup=Active", "retention_days=TTL", "backup_type=BackupType"},
	"vmongobackup": {"backup_days=DataFullBackupPeriods", "backup_time=DataFullBackupTime", "retention_days=DataBackupRetentionDay", "auto_backup=AutoBackup", "backup_encrypted=EnableBackupEncrypt"},
}

// Only numerical tuning knobs and known eviction policies can expose values.
// Never store free-form parameter values, SQL, passwords or connection strings.
var numericKnob = regexp.MustCompile("^(max_connections|maxclients|timeout|slowms|slow_query_log|heartbeat|channel_max|frame_max|tcp-keepalive|long_query_time|work_mem|shared_buffers|innodb_buffer_pool_size|slowlog-log-slower-than|slowlog-max-len|vm_memory_high_watermark|disk_free_limit|consumer_timeout)$")
var numberValue = regexp.MustCompile("^[0-9]{1,20}([.][0-9]{1,10})?(ms|s|kB|MB|GB)?$")
var eviction = regexp.MustCompile("^(noeviction|(allkeys|volatile)-(lru|lfu|random)|volatile-ttl)$")

func collectParameters(a *Asset, op string, rows []M) {
	name, value := "Name", "Value"
	switch op {
	case "brdsparams", "bredisparams":
		name, value = "name", "value"
	case "vrdsparams":
		name, value = "ParameterName", "ParameterValue"
	case "vmongoparams":
		name, value = "ParameterNames", "ParameterValue"
	case "vredisparams":
		name, value = "ParamName", "CurrentValue"
	}
	values := []string{}
	for _, m := range rows {
		key, ok := m[name].(string)
		check(ok && key != "")
		k, v := strings.ToLower(key), str(m[value])
		if numericKnob.MatchString(k) && numberValue.MatchString(v) || k == "maxmemory-policy" && eviction.MatchString(v) {
			values = append(values, k+" = "+v)
		}
	}
	sort.Strings(values)
	result := make([]any, len(values))
	for i, v := range values {
		result[i] = v
	}
	root := Ops[op].Root + "[]"
	a.set(op, "parameter_count", root, float64(len(rows)))
	a.set(op, "safe_parameters", root+"."+value, result)
}
