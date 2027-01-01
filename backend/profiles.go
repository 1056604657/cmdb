package main

import (
	"github.com/1056604657/cmdb/backend/collector"
	"gorm.io/gorm"
)

// Resolve related objects in one scoped query. Never use another batch to
// decorate a path. Source URLs and retained values stay on the detail endpoint.
type Profile struct {
	ID      string            `json:"id"`
	Kind    string            `json:"kind"`
	Native  string            `json:"native_id"`
	Product string            `json:"product"`
	Name    string            `json:"name"`
	Fields  M                 `json:"fields"`
	Units   map[string]string `json:"units,omitempty"`
}

func profiles(tx *gorm.DB, root Resource, paths []Path, ids []string) map[string]Profile {
	seen := map[string]bool{}
	for _, p := range paths {
		for _, s := range p.Steps {
			if !seen[s.ID] && s.ID != root.ID {
				ids = append(ids, s.ID)
				seen[s.ID] = true
			}
		}
	}
	out := map[string]Profile{}
	if len(ids) == 0 {
		return out
	}
	var rows []Resource
	must(tx.Select("id,kind,native,product,name,fields,sources").Where("scope=? AND batch=? AND missing=0 AND id IN ?", root.Scope, root.Batch, ids).Find(&rows).Error)
	for _, r := range rows {
		units := map[string]string{}
		for k, v := range r.Sources {
			if v["retained"] == true {
				delete(r.Fields, k)
				continue
			}
			if unit, ok := v["unit"].(string); ok {
				units[k] = unit
			}
		}
		out[r.ID] = Profile{r.ID, r.Kind, r.Native, r.Product, r.Name, r.Fields, units}
	}
	return out
}

// Failed product collection is not evidence that a particular host uses it.
func networkGaps(report collector.Report) []string {
	out := []string{}
	for _, k := range []string{"VPC", "net.subnet", "bcc_interfaces", "ENI", "EIP", "net.route_table", "NAT", "SG", "ESG", "ACL", "BLB", "Classic BLB", "CLB", "ALB", "NLB", "firewall", "waf", "interconnect", "vpn"} {
		if v, ok := report[k]; ok && v.Status == "failed" {
			name := v.Label
			if name == "" {
				name = k
			}
			out = append(out, name)
		}
	}
	return out
}
