package main

import (
	"fmt"
	"strconv"

	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/version"
)

func (a *app) cmdStatus(args []string) int {
	fs := a.newFlagSet("status")
	fs.Usage = func() {
		fmt.Fprint(a.errOut, "Usage: em-wall status [--json]\n\nDaemon health, version, upstream DNS and rule count.\n")
	}
	pos, code, done := parseFlags(fs, args)
	if done {
		return code
	}
	if len(pos) > 0 {
		return a.usageErr("status takes no arguments")
	}

	var st ipc.StatusResult
	if err := a.call(ipc.MethodStatus, nil, &st); err != nil {
		return a.fail(err)
	}
	if a.json {
		if err := a.emitJSON(st); err != nil {
			return a.fail(err)
		}
		return exitOK
	}

	a.table([]string{"FIELD", "VALUE"}, [][]string{
		{"power", powerLabel(st.Power)},
		{"version", st.Version},
		{"uptime", st.Uptime},
		{"listen", st.ListenAddr},
		{"upstream", st.UpstreamDNS},
		{"rules", strconv.Itoa(st.RuleCount)},
		{"block encrypted dns", yesNo(st.BlockEncryptedDNS)},
	})
	if st.ChallengeSplits > 0 {
		fmt.Fprintf(a.errOut, "warning: %d site(s) can't pass their bot check: the check leaves by another exit — see `em-wall challenges`.\n", st.ChallengeSplits)
	}
	for _, sub := range st.ExitWarnings {
		fmt.Fprintf(a.errOut, "warning: subscription %q now leaves from new exit IPs — rules keep routing; confirm in the app (Rules).\n", sub)
	}
	if st.UpdateAvailable != "" {
		fmt.Fprintf(a.errOut, "em-wall %s is available — open the app to install it.\n", st.UpdateAvailable)
	}
	if w := versionSkew(st.Version); w != "" {
		fmt.Fprintln(a.errOut, w)
	}
	return exitOK
}

func powerLabel(mode string) string {
	switch mode {
	case ipc.PowerOff:
		return "off"
	case ipc.PowerBlocksOnly:
		return "blocks only (proxies bypassed)"
	case "":
		return "on" // a daemon from before the power switch
	}
	return mode
}

// cmdPower sets the power switch: on, blocks-only or off.
func (a *app) cmdPower(cmd string, args []string, mode string) int {
	fs := a.newFlagSet(cmd)
	fs.Usage = func() {
		switch mode {
		case ipc.PowerOff:
			fmt.Fprint(a.errOut, "Usage: em-wall off\n\nSwitch em-wall off without uninstalling: no rule applies, its routes are\nremoved, proxied connections close and the system DNS is put back.\n")
		case ipc.PowerBlocksOnly:
			fmt.Fprint(a.errOut, "Usage: em-wall blocks\n\nBlock rules keep applying; route rules don't, so proxied names go out\ndirectly. Its routes are removed and proxied connections close.\n")
		default:
			fmt.Fprint(a.errOut, "Usage: em-wall on\n\nSwitch every rule back on after \"em-wall off\" or \"em-wall blocks\".\n")
		}
	}
	pos, code, done := parseFlags(fs, args)
	if done {
		return code
	}
	if len(pos) > 0 {
		return a.usageErr(cmd + " takes no arguments")
	}
	var res ipc.PowerResult
	if err := a.call(ipc.MethodPowerSet, ipc.PowerSetParams{Mode: mode}, &res); err != nil {
		return a.fail(err)
	}
	if a.json {
		if err := a.emitJSON(res); err != nil {
			return a.fail(err)
		}
		return exitOK
	}
	fmt.Fprintf(a.out, "em-wall: %s\n", powerLabel(res.Mode))
	return exitOK
}

// versionSkew warns when the CLI and the daemon were built from
// different releases — the IPC surface can differ, so a mismatch is
// what "method not found" errors usually trace back to. A "dev" build
// on either side is a local build, where mismatch is expected.
func versionSkew(daemonVer string) string {
	if version.Version == "dev" || daemonVer == "dev" || daemonVer == version.Version {
		return ""
	}
	return fmt.Sprintf("warning: cli is %s but the daemon is %s — reinstall from the app to match",
		version.Version, daemonVer)
}
