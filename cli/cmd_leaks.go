package main

import (
	"fmt"
	"strconv"

	"github.com/ehsan/em-wall/core/ipc"
)

// cmdLeaks lists connections that go out directly although a route rule
// means them to be routed (daemon/leaks.go).
func (a *app) cmdLeaks(args []string) int {
	fs := a.newFlagSet("leaks")
	fs.Usage = func() {
		fmt.Fprint(a.errOut, "Usage: em-wall leaks [--json]\n\nConnections that bypass a route rule: an app reaching an address a routed\nservice owns without going through the rule's proxy. SUGGEST is the range\nto add as an IP rule, bound like the rule.\n")
	}
	pos, code, done := parseFlags(fs, args)
	if done {
		return code
	}
	if len(pos) > 0 {
		return a.usageErr("leaks takes no arguments")
	}
	var res ipc.LeaksResult
	if err := a.call(ipc.MethodLeaksList, nil, &res); err != nil {
		return a.fail(err)
	}
	if a.json {
		if err := a.emitJSON(res); err != nil {
			return a.fail(err)
		}
		return exitOK
	}
	if !res.Active {
		fmt.Fprintln(a.out, "Route rules are off (blocks only / off) — nothing to check.")
		return exitOK
	}
	if len(res.Leaks) == 0 {
		fmt.Fprintln(a.out, "No leaks: every connection to a routed service goes through its rule.")
		return exitOK
	}
	rows := make([][]string, 0, len(res.Leaks))
	for _, l := range res.Leaks {
		owner := l.Org
		if l.GroupName != "" {
			owner = l.GroupName
		}
		rows = append(rows, []string{l.App, l.IP, owner, l.Iface, strconv.Itoa(l.Conns), l.RulePattern + " → " + l.RuleIface, l.Suggest})
	}
	a.table([]string{"APP", "ADDRESS", "OWNER", "VIA", "OPEN", "RULE", "SUGGEST"}, rows)
	return exitOK
}
