package collector

import (
	"embed"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"
)

//go:embed operations.json baidu.json volcengine.json
var files embed.FS

type M = map[string]any
type Operation struct {
	Provider, Root, Paging, Service, Operation, Version, Label, URL, Product string
	Array                                                                    bool
	Fields                                                                   map[string]map[string]string
}

var Ops map[string]Operation

func init() {
	b, _ := files.ReadFile("operations.json")
	if err := json.Unmarshal(b, &Ops); err != nil {
		panic(err)
	}
}

type Fetch func(string, M) (M, error)

func Replay(provider string) Fetch {
	b, _ := files.ReadFile(provider + ".json")
	var data map[string]M
	json.Unmarshal(b, &data)
	return func(s string, p M) (M, error) {
		if v := data[s]; v != nil {
			return v, nil
		}
		for _, x := range p {
			if v := data[s+"/"+str(x)]; v != nil {
				return v, nil
			}
		}
		return nil, fmt.Errorf("missing sample %s", s)
	}
}

type Asset struct {
	Kind    string       `json:"kind"`
	Parent  string       `json:"parent"`
	Product string       `json:"product"`
	Fields  M            `json:"fields"`
	Sources map[string]M `json:"sources"`
	Links   []Link       `json:"links"`
}
type Link struct {
	Relation string `json:"relation"`
	Target   string `json:"target"`
	Reason   string `json:"reason,omitempty"`
}

func (a *Asset) ID() string      { return str(a.Fields["native_id"]) }
func (a *Asset) Key() string     { return key(a.Kind, a.Parent, a.ID()) }
func key(k, p, id string) string { b, _ := json.Marshal([]string{k, p, id}); return string(b) }
func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

type reader struct {
	observer                 Observer
	product                  string
	report                   Report
	added                    []string
	provider, source, region string
	fetch                    Fetch
	counts                   map[string]M
	items                    map[string]*Asset
}
type invalid string

func (e invalid) Error() string { return string(e) }

func check(ok bool) {
	if !ok {
		panic(invalid("响应字段、关联标识或分页不完整"))
	}
}
func Collect(provider string, fetch Fetch) (map[string]*Asset, map[string]M, error) {
	selected := DemoProducts + ",settings"
	if provider == "volcengine" {
		selected += ",postgres,efs,rabbit"
	} else {
		selected += ",functions"
	}
	return CollectSelected(provider, fetch, selected)
}

func CollectSelected(provider string, fetch Fetch, selected string) (map[string]*Asset, map[string]M, error) {
	return CollectRegion(provider, "", fetch, selected)
}
func CollectRegion(provider, region string, fetch Fetch, selected string) (assets map[string]*Asset, counts map[string]M, err error) {
	r := reader{provider: provider, region: region, fetch: fetch, counts: map[string]M{}, items: map[string]*Asset{}}
	defer func() {
		if x := recover(); x != nil {
			if _, ok := x.(invalid); !ok {
				panic(x)
			}
			if c := r.counts[r.source]; c != nil {
				markFailed(c, x.(invalid))

			}
			assets = nil
			counts = r.counts
			err = fmt.Errorf("%s: %s", r.source, x)
		}
	}()
	check(provider == "baidu" || provider == "volcengine")
	products := map[string]bool{}
	for _, v := range strings.Split(selected, ",") {
		k := strings.TrimSpace(v)
		if k == "" {
			continue
		}
		if !Supported(provider, k) {
			panic(invalid("产品名无效"))
		}
		products[k] = true
	}
	r.discoverRegions()
	r.inventory()
	r.managed(products)
	r.extended(products)
	if products["settings"] {
		r.settingsFor(products)
	}
	r.resolveExtended()
	reconcile(r.items)
	return r.items, r.counts, nil
}
func obj(v any) M       { m, ok := v.(M); check(ok && m != nil); return m }
func array(v any) []any { a, ok := v.([]any); check(ok); return a }
func field(row M, path string) any {
	if path == "" {
		return row
	}
	k, rest, _ := strings.Cut(path, ".")
	v := row[strings.TrimSuffix(k, "[]")]
	if v == nil {
		return nil
	}
	if strings.HasSuffix(k, "[]") {
		a := array(v)
		if rest == "" {
			return a
		}
		out := []any{}
		for _, x := range a {
			out = append(out, field(obj(x), rest))
		}
		return out
	}
	if rest == "" {
		return v
	}
	return field(obj(v), rest)
}
func (r *reader) rows(s string, args ...M) []M {
	op := Ops[s]
	r.source = s
	check(op.Provider == r.provider)
	p := M{}
	if s == "bmongo" {
		p["manner"] = "marker"
	}
	if len(args) > 0 {
		maps.Copy(p, args[0])
	}
	c := r.counts[s]
	if c == nil {
		c = M{"label": op.Label, "url": op.URL, "records": 0, "pages": 0}
		r.counts[s] = c
	}
	seen := map[string]bool{}
	items := []M{}
	total := -1
	for page := 1; page <= 10000; page++ {
		switch op.Paging {
		case "Marker/MaxItems":
			p["MaxItems"] = 50
		case "marker/maxKeys":
			p["maxKeys"] = 50
		case "NextToken/MaxResults":
			p["MaxResults"] = 50
		case "PageNum/PageSize":
			p["PageNum"] = page
			p["PageSize"] = 50
		case "Page/PageSize":
			p["Page"] = page
			p["PageSize"] = 50
		case "marker":
		case "PageNumber/PageSize":
			p["PageNumber"] = page
			p["PageSize"] = 50
		case "pageNo/pageSize":
			p["pageNo"] = page
			p["pageSize"] = 50
		default:
			check(op.Paging == "single")
		}
		if r.observer != nil {
			r.observer.Request(r.product, s, page)
		}
		start := time.Now()
		d, e := r.fetch(s, maps.Clone(p))
		ms, _ := c["duration_ms"].(int64)
		c["duration_ms"] = ms + time.Since(start).Milliseconds()
		calls, _ := c["calls"].(int)
		c["calls"] = calls + 1
		c["status"] = "ok"
		if e != nil {
			if reason, ok := e.(invalid); ok {
				panic(reason)
			}
			panic(invalid("请求失败，检查权限或网络"))
		}
		check(field(d, "ResponseMetadata.Error") == nil)
		if op.Provider == "volcengine" && (strings.HasSuffix(s, "backup") || strings.HasSuffix(s, "params")) {
			if id := field(d, "Result.InstanceId"); id != nil {
				check(id == p["InstanceId"])
			}
		}
		if s == "bwaf" {
			check(d["success"] == true)
		}
		data := field(d, op.Root)
		before := len(items)
		if !op.Array {
			items = append(items, obj(data))
		} else {
			for _, v := range array(data) {
				items = append(items, obj(v))
			}
		}
		c["pages"] = c["pages"].(int) + 1
		c["records"] = c["records"].(int) + len(items) - before
		if r.observer != nil {
			r.observer.Page(len(items) - before)
		}
		var next any
		arg := "NextToken"
		switch op.Paging {
		case "single":
			if s == "vnasmount" || s == "vefsmount" || s == "vmongoparams" {
				n := field(d, "Result.TotalCount")
				if s == "vmongoparams" {
					n = field(d, "Result.Total")
				}
				if n != nil {
					check(n == float64(len(items)))
				}
			}
			if s == "vrdsparams" || s == "vpgparams" {
				if n := field(d, "Result.ParameterCount"); n != nil {
					count, err := strconv.Atoi(str(n))
					check(err == nil && count == len(items))
				}
			}
			return items
		case "Marker/MaxItems":
			next = d["NextMarker"]
			arg = "Marker"
			if next == nil || next == "" {
				return items
			}
		case "marker/maxKeys", "marker":
			flag := d["isTruncated"]
			if v, ok := d["truncated"]; ok {
				check(flag == nil || flag == v)
				flag = v
			}
			check(flag == true || flag == false)
			if flag == false {
				return items
			}
			next = d["nextMarker"]
			arg = "marker"
		case "NextToken/MaxResults":
			next = field(d, "Result.NextToken")
			if n := field(d, "Result.TotalCount"); n != nil {
				count, ok := n.(float64)
				check(ok && count == float64(int(count)) && int(count) >= len(items) && (total < 0 || int(count) == total))
				total = int(count)
			}
			if next == nil || next == "" {
				check(total < 0 || total == len(items))
				return items
			}
		default:
			root, _, _ := strings.Cut(op.Root, ".")
			n, num := "TotalCount", "PageNumber"
			if op.Provider == "baidu" {
				n, num = "totalCount", "pageNo"
			}
			info := d
			if s != "bas" && s != "basnodes" && s != "bstore" && op.Service != "TLS" {
				info = obj(d[root])
			}
			switch s {
			case "vcdn":
				n, num = "Total", "PageNum"
			case "vwaf":
				num = "CurrentPage"
			case "bwaf":
				n, num = "tableCount", ""
			case "vredisparams":
				n, num = "TotalParamsNum", ""
			case "vtls", "vtopic", "vrabbit", "vrabbitparams", "vkafka":
				n, num = "Total", ""
			}
			if s == "vmongo" || s == "vrds" || s == "vpg" || s == "vzones" {
				n = "Total"
			}
			if s == "vredis" {
				n = "TotalInstancesNum"
			}
			// Database and cache responses include totals without echoing the page number.
			if info[num] == nil && (s == "vmongo" || s == "vrds" || s == "vpg" || s == "vredis") {
				num = ""
			}
			count, ok := info[n].(float64)
			check(ok && count == float64(int(count)) && (num == "" || info[num] == float64(page)) && int(count) >= len(items) && (total < 0 || total == int(count)))
			total = int(count)
			if total == len(items) {
				return items
			}
			check(before < len(items))
			continue
		}
		token, ok := next.(string)
		check(ok && token != "" && !seen[token] && before < len(items))
		seen[token] = true
		p[arg] = token
	}
	panic(invalid("page limit"))
}
func item(kind, product, parent string) *Asset {
	return &Asset{kind, parent, product, M{}, map[string]M{}, nil}
}
func (a *Asset) set(s, k, path string, v any) {
	if v == nil {
		return
	}
	for _, x := range many(v) {
		switch x.(type) {
		case nil, string, float64, bool:
		default:
			check(false)
		}
	}
	src := M{"path": path, "api": s, "url": Ops[s].URL, "label": Ops[s].Label}
	if k == "size" || k == "memory" || k == "vcpus" {
		n, e := strconv.ParseUint(str(v), 10, 53)
		check(e == nil && n > 0)
		v = float64(n)
		if k != "vcpus" {
			src["unit"] = "GB"
			if s[0] == 'v' {
				if k == "size" {
					src["unit"] = "GiB"
				} else {
					src["unit"] = "MiB"
				}
			}
		}
	}
	a.Fields[k] = v
	a.Sources[k] = src
}
func (a *Asset) read(s string, row M, extras ...string) *Asset {
	op := Ops[s]
	prefix := op.Root
	if op.Array {
		prefix += "[]"
	}
	if prefix != "" {
		prefix += "."
	}
	if a.Kind == "policy.rule" {
		if s == "vsg" {
			prefix += "Permissions[]."
		} else {
			prefix += "rules[]."
		}
	}
	if s == "vcsgp" || s == "vnsgp" {
		prefix += "Servers[]."
	}
	// Only normalize a tag collection returned on this resource itself.
	if a.Kind != "policy.rule" {
		fieldName, k, v := "tags", "tagKey", "tagValue"
		if op.Provider == "volcengine" {
			fieldName, k, v = "Tags", "Key", "Value"
		}
		if s == "vrdsdetail" || s == "vpgdetail" {
			rowForTags, _ := row["BasicInfo"].(M)
			if s == "vpgdetail" {
				fieldName = "InstanceTag"
			}
			a.readTags(s, rowForTags, prefix+"BasicInfo.", fieldName, k, v)
		} else {
			a.readTags(s, row, prefix, fieldName, k, v)
		}
	}
	return a.readFields(s, row, prefix, extras...)
}
func (a *Asset) readTags(s string, row M, prefix, fieldName, k, v string) {
	op := Ops[s]
	if raw, ok := row[fieldName].([]any); ok {
		tags := M{}
		valid := true
		for _, t := range raw {
			entry, _ := t.(M)
			key, keyOK := entry[k].(string)
			val, valOK := entry[v].(string)
			if !keyOK || key == "" || !valOK {
				valid = false
				break
			}
			if prev, exists := tags[key]; exists && prev != val {
				valid = false
				break
			}
			tags[key] = val
		}
		if valid {
			a.Fields["tags"] = tags
			a.Sources["tags"] = M{"path": prefix + fieldName + "[]", "api": s, "url": op.URL, "label": op.Label}
		}
	}
}
func (a *Asset) readFields(s string, row M, prefix string, extras ...string) *Asset {
	op := Ops[s]
	for k, path := range op.Fields[a.Kind] {
		check(strings.HasPrefix(path, prefix))
		a.set(s, k, path, field(row, strings.TrimPrefix(path, prefix)))
	}
	for _, x := range extras {
		k, p, _ := strings.Cut(x, "=")
		a.set(s, k, prefix+p, field(row, p))
	}
	return a
}
func many(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	return []any{v}
}
func (a *Asset) link(rel, k, parent string, v any) {
	for _, x := range many(v) {
		if x != nil && x != "" {
			id, ok := x.(string)
			check(ok)
			a.Links = append(a.Links, Link{Relation: rel, Target: key(k, parent, id)})
		}
	}
}
func (r *reader) add(a *Asset) *Asset {
	_, ok := a.Fields["native_id"].(string)
	check(ok && a.ID() != "" && r.items[a.Key()] == nil)
	for _, t := range [][3]string{{"vpc_ref", "所属网络", "net.vpc"}, {"subnet_ref", "所属子网", "net.subnet"}, {"groups", "绑定安全组", "policy.group"}, {"cluster_ref", "所属集群", "k8s.cluster"}, {"source_snapshot", "源快照", "storage.snapshot"}, {"volume_ref", "源云盘", "storage.disk"}} {
		a.link(t[1], t[2], "", a.Fields[t[0]])
	}
	r.items[a.Key()] = a
	if r.report != nil {
		r.added = append(r.added, a.Key())
	}
	return a
}
