package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ehsan/em-wall/core/ipc"
)

// cmdChallenges lists sites whose bot check (Cloudflare, AWS WAF) leaves
// through another exit than the site, and fixes one on request
// (daemon/challengewatch.go).
func (a *app) cmdChallenges(args []string) int {
	if len(args) > 0 && args[0] == "fix" {
		return a.challengesFix(args[1:])
	}
	fs := a.newFlagSet("challenges")
	fs.Usage = func() {
		fmt.Fprint(a.errOut, `Usage: em-wall challenges [--json]
       em-wall challenges fix <rule-id> <provider> site|challenge [--accept-multi-exit]

Sites behind a bot check (Cloudflare's challenge, AWS WAF) whose check runs on
hosts that leave through a different exit than the site. The provider ties the
solved check to the client's IP, so such a site never opens ("Just a moment…").

fix … site       moves the site's rule to the challenge hosts' exit.
fix … challenge  moves the provider's challenge hosts to the site's exit
                 (every other site behind that provider follows them).
`)
	}
	pos, code, done := parseFlags(fs, args)
	if done {
		return code
	}
	if len(pos) > 0 {
		return a.usageErr("challenges takes no arguments (or: challenges fix …)")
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
		fmt.Fprintln(a.out, "Route rules are off (blocks only / off) — every name leaves direct, nothing can split.")
		return exitOK
	}
	if len(res.Splits) == 0 {
		fmt.Fprintf(a.out, "No splits: %d site(s) checked, %d behind a challenge, each on the same exit as its challenge.\n", res.Checked, res.Challenged)
		return exitOK
	}
	rows := make([][]string, 0, len(res.Splits))
	for _, s := range res.Splits {
		var ch []string
		for _, c := range s.Challenges {
			ch = append(ch, c.Host+" → "+challengeHostExit(c))
		}
		rows = append(rows, []string{
			strconv.FormatInt(s.RuleID, 10), s.RulePattern + " → " + exitLabel(s.RuleIface),
			s.Provider, strings.Join(s.Hosts, ", "), strings.Join(ch, "; "),
		})
	}
	a.table([]string{"RULE", "SITE", "PROVIDER", "CHALLENGED", "CHALLENGE HOSTS"}, rows)
	fmt.Fprintln(a.errOut, "fix with: em-wall challenges fix <rule-id> <provider> site|challenge")
	return exitOK
}

func (a *app) challengesFix(args []string) int {
	fs := a.newFlagSet("challenges fix")
	acceptMulti := fs.Bool("accept-multi-exit", false, "confirm routing through a subscription whose nodes leave from several exit IPs")
	fs.Usage = func() {
		fmt.Fprint(a.errOut, "Usage: em-wall challenges fix <rule-id> <provider> site|challenge [--accept-multi-exit]\n")
		fs.PrintDefaults()
	}
	pos, code, done := parseFlags(fs, args)
	if done {
		return code
	}
	if len(pos) != 3 {
		return a.usageErr("challenges fix takes a rule ID, a provider and a side")
	}
	id, err := strconv.ParseInt(pos[0], 10, 64)
	if err != nil {
		return a.usageErr("invalid rule ID %q", pos[0])
	}
	side := pos[2]
	if side != ipc.ChallengeFixSite && side != ipc.ChallengeFixChallenge {
		return a.usageErr("side must be %q or %q", ipc.ChallengeFixSite, ipc.ChallengeFixChallenge)
	}
	var res ipc.ChallengesFixResult
	if err := a.call(ipc.MethodChallengesFix, ipc.ChallengesFixParams{
		RuleID: id, Provider: pos[1], Side: side, AckExits: *acceptMulti,
	}, &res); err != nil {
		return a.failExit(err)
	}
	if a.json {
		if err := a.emitJSON(res); err != nil {
			return a.fail(err)
		}
		return exitOK
	}
	for _, r := range res.Changed {
		exit := ""
		if r.Action == "route" {
			exit = r.Interface
		}
		fmt.Fprintf(a.out, "rule %d %s → %s\n", r.ID, r.Pattern, exitLabel(exit))
	}
	if len(res.Changed) == 0 {
		fmt.Fprintln(a.out, "Nothing to change: both sides already share an exit.")
	}
	return exitOK
}

// exitLabel names a stored exit, "" being the default route.
func exitLabel(iface string) string {
	if iface == "" {
		return "direct"
	}
	return iface
}

func challengeHostExit(c ipc.ChallengeHostDTO) string {
	if c.Blocked {
		return "blocked"
	}
	return exitLabel(c.RuleIface)
}
