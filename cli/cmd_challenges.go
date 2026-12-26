package main

import (
	"fmt"
	"strings"

	"github.com/ehsan/em-wall/core/ipc"
)

// cmdChallenges lists visited sites that answer with a bot check
// (Cloudflare, AWS WAF). The check leaves by the same exit as its site
// (daemon/challengewatch.go); only a rule that blocks it can break it.
func (a *app) cmdChallenges(args []string) int {
	fs := a.newFlagSet("challenges")
	fs.Usage = func() {
		fmt.Fprint(a.errOut, `Usage: em-wall challenges [--json]

Sites visited in the last day that ask for a bot check (Cloudflare's
challenge, AWS WAF). The provider ties the solved check to the client's IP, so
em-wall sends the check through the same exit as the site, whatever the rules
say about the check's own hosts. A rule that blocks those hosts still applies,
and keeps the site from opening.
`)
	}
	pos, code, done := parseFlags(fs, args)
	if done {
		return code
	}
	if len(pos) > 0 {
		return a.usageErr("challenges takes no arguments")
	}
	var res ipc.ChallengesResult
	if err := a.call(ipc.MethodChallengesList, nil, &res); err != nil {
		return a.fail(err)
	}
	if a.json {
		if err := a.emitJSON(res); err != nil {
			return a.fail(err)
		}
		return exitOK
	}
	if !res.Active {
		fmt.Fprintln(a.out, "em-wall is off, so it isn't watching for bot checks.")
		return exitOK
	}
	if len(res.Sites) == 0 {
		fmt.Fprintln(a.out, "No site visited in the last day asked for a bot check.")
		return exitOK
	}
	rows := make([][]string, 0, len(res.Sites))
	for _, s := range res.Sites {
		status := "same exit as the site"
		if len(s.BlockedBy) > 0 {
			var by []string
			for _, b := range s.BlockedBy {
				by = append(by, fmt.Sprintf("%s by rule %d (%s)", b.Host, b.RuleID, b.RulePattern))
			}
			status = "blocked: " + strings.Join(by, ", ")
		}
		rows = append(rows, []string{s.Host, s.ProviderName, s.Exit, status})
	}
	a.table([]string{"SITE", "CHECK", "EXIT", "STATUS"}, rows)
	return exitOK
}
