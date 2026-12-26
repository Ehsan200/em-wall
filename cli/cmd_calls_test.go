package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/ipc"
)

func TestCalls(t *testing.T) {
	callsPoll = time.Millisecond
	asked := 0
	s := newStub(t, map[string]stubHandler{
		ipc.MethodCallsStatus: func(raw json.RawMessage) (any, error) {
			var p ipc.CallsStatusParams
			_ = json.Unmarshal(raw, &p)
			if p.Check {
				asked = 1
			} else if asked > 0 {
				asked++
			}
			return ipc.CallsResult{Checking: asked == 1 || asked == 2, Services: []ipc.CallServiceDTO{
				{Service: "meet", Name: "Google Meet", Enabled: true, Direct: true, Reason: ipc.CallReasonFaster, DirectMs: 168, ProxyMs: 304, Via: "nj-1"},
				{Service: "teams", Name: "Microsoft Teams", Reason: ipc.CallReasonOff, DirectMs: -1, ProxyMs: -1},
			}}, nil
		},
	})
	code, out, _ := runCLI(s.sock, "calls", "--check")
	if code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	if asked != 3 {
		t.Errorf("polled to state %d; want it to stop once the measurement ended", asked)
	}
	for _, want := range []string{"meet", "direct (faster)", "168ms", "304ms (nj-1)", "teams", "by the rules"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestCallsSwitch(t *testing.T) {
	var got []ipc.SettingsSetParams
	s := newStub(t, map[string]stubHandler{
		ipc.MethodSettingsSet: func(raw json.RawMessage) (any, error) {
			var p ipc.SettingsSetParams
			_ = json.Unmarshal(raw, &p)
			got = append(got, p)
			return nil, nil
		},
	})
	code, out, _ := runCLI(s.sock, "calls", "meet", "on")
	if code != exitOK || !strings.Contains(out, "real IP") {
		t.Errorf("exit = %d, output %q; want the IP warning", code, out)
	}
	if code, _, _ := runCLI(s.sock, "calls", "Teams", "off"); code != exitOK {
		t.Errorf("exit = %d", code)
	}
	if len(got) != 2 || got[0] != (ipc.SettingsSetParams{Key: ipc.SettingCallsMeet, Value: "true"}) ||
		got[1] != (ipc.SettingsSetParams{Key: ipc.SettingCallsTeams, Value: "false"}) {
		t.Errorf("settings = %+v", got)
	}
	for _, args := range [][]string{{"calls", "zoom", "on"}, {"calls", "meet", "maybe"}, {"calls", "meet"}} {
		if code, _, _ := runCLI(s.sock, args...); code != exitUsage {
			t.Errorf("%v: exit = %d, want usage", args, code)
		}
	}
	if len(got) != 2 {
		t.Error("a bad command changed a setting")
	}
}

func TestChallenges(t *testing.T) {
	res := ipc.ChallengesResult{Active: true, Sites: []ipc.ChallengeSiteDTO{
		{Host: "sandbox.taamir.ae", ProviderName: "Cloudflare", Exit: "v2rayn"},
		{Host: "id.atlassian.com", ProviderName: "AWS WAF", Exit: "direct", BlockedBy: []ipc.ChallengeBlockDTO{
			{Host: "token.awswaf.com", RuleID: 12, RulePattern: "*.awswaf.com"}}},
	}}
	s := newStub(t, map[string]stubHandler{
		ipc.MethodChallengesList: func(json.RawMessage) (any, error) { return res, nil },
	})
	code, out, _ := runCLI(s.sock, "challenges")
	if code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	for _, want := range []string{"sandbox.taamir.ae", "v2rayn", "same exit as the site", "blocked: token.awswaf.com by rule 12 (*.awswaf.com)"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if code, _, _ := runCLI(s.sock, "challenges", "fix", "1", "cloudflare", "site"); code != exitUsage {
		t.Errorf("the removed fix command: exit = %d, want usage", code)
	}
	res = ipc.ChallengesResult{}
	if _, out, _ := runCLI(s.sock, "challenges"); !strings.Contains(out, "off") {
		t.Errorf("while off: %q", out)
	}
}
