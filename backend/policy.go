package main

import "strings"

func fresh(r *Resource, k string) string {
	if r.Sources[k]["retained"] == true {
		return ""
	}
	return strings.Trim(txt(r.Fields[k]), "[]")
}

// A BLB pool can expose many ports. Group membership alone is insufficient.
// Conflict in any supplied discriminator overrides a positive match.
func policyMember(listener, rule, member *Resource) bool {
	if rule == nil || rule.Product != "BLB" {
		return true
	}
	if v := fresh(member, "listener_port"); v != "" && v != fresh(listener, "port") {
		return false
	}
	if v := fresh(member, "port_type"); v != "" && fresh(rule, "port_type") != "" && !strings.EqualFold(v, fresh(rule, "port_type")) {
		return false
	}
	policy, port := fresh(member, "policy_id"), fresh(rule, "backend_port")
	if policy != "" && policy != rule.Native {
		return false
	}
	if port != "" && port != fresh(member, "port") {
		return false
	}
	return policy != "" || port != ""
}

func targetLabel(rule, g *Resource) string {
	ids, _ := rule.Fields["forward_groups"].([]any)
	w, _ := rule.Fields["group_weights"].([]any)
	if fresh(rule, "forward_groups") != "" && fresh(rule, "group_weights") != "" {
		for i, id := range ids {
			if id == g.Native && i < len(w) && w[i] != nil {
				return "转发至 · 权重 " + txt(w[i])
			}
		}
	}
	return "转发至"
}
