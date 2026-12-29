package collector

import "strings"

// Provider API values are not console product abbreviations. Keep unknown
// bindings visible so that they can be audited without guessing by address.
func linkEIP(a *Asset) {
	if str(a.Fields["attached_id"]) == "" {
		return
	}
	var kind, parent string
	switch strings.ToLower(str(a.Fields["attached_type"])) {
	case "bcc", "ecs", "ecsinstance":
		kind = vm
	case "eni", "networkinterface":
		kind = "net.eni"
	case "vpn", "vpngateway":
		kind = "net.vpn"
	case "nat", "natgateway", "natgw":
		kind = "net.nat"
	case "blb", "clb", "clbinstance":
		kind = "lb.instance"
	case "alb", "albinstance":
		kind, parent = "lb.instance", "va/"
	case "nlb", "nlbinstance":
		kind, parent = "lb.instance", "vn/"
	default:
		kind = "unknown." + str(a.Fields["attached_type"])
	}
	a.link("绑定对象", kind, parent, a.Fields["attached_id"])
}

func readALBRule(a *Asset, z M, parent string) {
	// Standard ALB uses ordered actions. The legacy form can have a stale
	// ServerGroupId next to a redirect, so explicit terminal actions win.
	var actions []string
	var ids, weights, conditions []any
	for _, v := range children(z, "RuleConditions") {
		c := obj(v)
		for _, k := range []string{"HostConfig", "PathConfig", "SourceIpConfig", "MethodConfig", "HttpRequestMethodConfig"} {
			if x := field(c, k+".Values[]"); x != nil {
				for _, s := range many(x) {
					conditions = append(conditions, k+"="+str(s))
				}
			}
		}
	}
	if len(conditions) > 0 {
		a.set("varules", "conditions", "Result.Rules[].RuleConditions[]", conditions)
	}
	redirect := false
	forward := func(c M) {
		for _, v := range children(c, "ServerGroupTuples") {
			tuple := obj(v)
			check(str(tuple["ServerGroupId"]) != "")
			ids = append(ids, tuple["ServerGroupId"])
			weights = append(weights, tuple["Weight"])
		}
	}
	record := func(x M, typ string) {
		if typ != "" {
			actions = append(actions, typ)
		}
		switch strings.ToLower(typ) {
		case "redirect", "fixedresponse", "fixed-response":
			redirect = true
		case "forwardgroup", "forward", "":
			if c := x["ForwardGroupConfig"]; c != nil {
				forward(obj(c))
			}
			if len(ids) == 0 && str(x["ServerGroupId"]) != "" {
				ids = append(ids, x["ServerGroupId"])
				weights = append(weights, nil)
			}
		}
	}
	source := "Result.Rules[]."
	actionPath := source + "RuleAction"
	if list := children(z, "RuleActions"); len(list) > 0 {
		source += "RuleActions[]."
		actionPath = source + "Type"
		for _, v := range list {
			x := obj(v)
			record(x, str(x["Type"]))
		}
	} else {
		record(z, str(z["RuleAction"]))
	}
	if len(actions) > 0 {
		a.set("varules", "action", actionPath, strings.Join(actions, " → "))
	}
	if redirect || len(ids) == 0 {
		return
	}
	if len(ids) == 1 && z["ServerGroupId"] == ids[0] && z["ForwardGroupConfig"] == nil && len(children(z, "RuleActions")) == 0 {
		a.set("varules", "group_ref", "Result.Rules[].ServerGroupId", ids[0])
	} else {
		a.set("varules", "forward_groups", source+"ForwardGroupConfig.ServerGroupTuples[].ServerGroupId", ids)
		a.set("varules", "group_weights", source+"ForwardGroupConfig.ServerGroupTuples[].Weight", weights)
	}
	a.link("转发至", "lb.group", parent, ids)
}

func portSuffix(port M) string {
	for _, k := range []string{"portId", "backendPort"} {
		if s := str(port[k]); s != "" {
			return s
		}
	}
	return "default"
}
func portKey(member, port M) string {
	return key(str(member["instanceId"]), portSuffix(port), key(str(port["backendPort"]), str(port["listenerPort"]), str(port["policyId"])))
}
