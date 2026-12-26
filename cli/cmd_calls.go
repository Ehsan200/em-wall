package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ehsan/em-wall/core/ipc"
)

// callsPoll and callsWait pace `calls --check`, which waits for a
// measurement running in the daemon.
var (
	callsPoll = 500 * time.Millisecond
	callsWait = 20 * time.Second
)

// cmdCalls shows and sets the call switches (daemon/calls.go).
func (a *app) cmdCalls(args []string) int {
	fs := a.newFlagSet("calls")
	check := fs.Bool("check", false, "measure both ways again first (takes a few seconds)")
	fs.Usage = func() {
		fmt.Fprint(a.errOut, `Usage: em-wall calls [--check] [--json]
       em-wall calls meet|teams on|off

Whether the audio and video of Google Meet and Microsoft Teams calls leaves
direct. With a service's switch on, em-wall measures its media servers both
ways and sends the media direct while that is clearly faster. Everything else
keeps following your rules. A direct call shows the service your real IP
address, so both switches are off by default.
`)
		fs.PrintDefaults()
	}
	pos, code, done := parseFlags(fs, args)
	if done {
		return code
	}
	switch len(pos) {
	case 0:
	case 2:
		return a.callsSet(pos[0], pos[1])
	default:
		return a.usageErr("calls takes no arguments, or a service (meet, teams) and on or off")
	}

	var res ipc.CallsResult
	if err := a.call(ipc.MethodCallsStatus, ipc.CallsStatusParams{Check: *check}, &res); err != nil {
		return a.fail(err)
	}
	if *check {
		for until := time.Now().Add(callsWait); time.Now().Before(until); {
			time.Sleep(callsPoll)
			res = ipc.CallsResult{}
			if err := a.call(ipc.MethodCallsStatus, ipc.CallsStatusParams{}, &res); err != nil {
				return a.fail(err)
			}
			if !res.Checking {
				break
			}
		}
	}
	if a.json {
		if err := a.emitJSON(res); err != nil {
			return a.fail(err)
		}
		return exitOK
	}
	rows := make([][]string, 0, len(res.Services))
	for _, s := range res.Services {
		sw := "off"
		if s.Enabled {
			sw = "on"
		}
		proxied := callMs(s.ProxyMs)
		if s.ProxyMs >= 0 && s.Via != "" {
			proxied += " (" + s.Via + ")"
		}
		rows = append(rows, []string{s.Service, sw, callState(s), callMs(s.DirectMs), proxied})
	}
	a.table([]string{"SERVICE", "SWITCH", "CALLS NOW", "DIRECT", "PROXY"}, rows)
	return exitOK
}

func (a *app) callsSet(service, state string) int {
	key := map[string]string{"meet": ipc.SettingCallsMeet, "teams": ipc.SettingCallsTeams}[strings.ToLower(service)]
	if key == "" {
		return a.usageErr("unknown service %q (want meet or teams)", service)
	}
	value := map[string]string{"on": "true", "off": "false"}[strings.ToLower(state)]
	if value == "" {
		return a.usageErr("want on or off, got %q", state)
	}
	if err := a.call(ipc.MethodSettingsSet, ipc.SettingsSetParams{Key: key, Value: value}, nil); err != nil {
		return a.fail(err)
	}
	if a.json {
		if err := a.emitJSON(map[string]any{"service": strings.ToLower(service), "enabled": value == "true"}); err != nil {
			return a.fail(err)
		}
		return exitOK
	}
	name := callServiceName(strings.ToLower(service))
	if value == "true" {
		fmt.Fprintf(a.out, "%s calls leave direct when that is faster. %s then sees your real IP address.\n", name, strings.Fields(name)[0])
	} else {
		fmt.Fprintf(a.out, "%s calls follow your rules.\n", name)
	}
	return exitOK
}

// callState says which way a service's calls go now, and why.
func callState(s ipc.CallServiceDTO) string {
	way := "by the rules"
	if s.Direct {
		way = "direct"
	}
	if s.Pending {
		return way + " (changes after the current call)"
	}
	switch s.Reason {
	case ipc.CallReasonPaused:
		return "direct (route rules are off)"
	case ipc.CallReasonUnrouted:
		return "direct (no rule routes them)"
	case ipc.CallReasonChecking:
		return way + " (measuring)"
	case ipc.CallReasonFaster:
		return way + " (faster)"
	case ipc.CallReasonProxyNoUDP:
		return way + " (the proxy carries no UDP)"
	case ipc.CallReasonSlower:
		return way + " (direct isn't faster)"
	case ipc.CallReasonBlocked:
		return way + " (this network blocks direct calls)"
	case ipc.CallReasonRouteFailed:
		return way + " (the direct route could not be installed)"
	case ipc.CallReasonNoNetwork:
		return way + " (no network)"
	}
	return way
}

func callMs(ms int) string {
	if ms < 0 {
		return "-"
	}
	return strconv.Itoa(ms) + "ms"
}
