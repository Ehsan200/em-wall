package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"app/internal/installer"

	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/update"
	"github.com/ehsan/em-wall/core/version"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is the Wails-bound surface. Every public method is callable from
// the Vue frontend via the generated `wailsjs/go/main/App` bindings.
//
// All real work happens in the daemon — App is a thin client that
// talks to it over the Unix socket.
type App struct {
	ctx        context.Context
	socketPath string
	pool       chan *ipc.Client // buffered channel used as a connection pool

	// Self-update state: the last release CheckForUpdate saw (so a
	// download knows its version, size and digest) and the cancel func
	// of the download in flight, if any.
	updMu     sync.Mutex
	updTarget *updateTarget
	updCancel context.CancelFunc
}

// rpcPoolCap is the max number of idle daemon connections kept open.
// Concurrent frontend calls each take their own connection, so up to
// rpcPoolCap calls can be in-flight at the same time without queueing.
const rpcPoolCap = 4

func NewApp(socketPath string) *App {
	if socketPath == "" {
		socketPath = ipc.DefaultSocketPath
	}
	return &App{
		socketPath: socketPath,
		pool:       make(chan *ipc.Client, rpcPoolCap),
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// domReady runs once the window and its webview exist.
func (a *App) domReady(ctx context.Context) {
	enableFullScreenButton()
}

// rpc takes a client from the pool or dials a fresh connection.
func (a *App) rpc() (*ipc.Client, error) {
	select {
	case c := <-a.pool:
		return c, nil
	default:
		c, err := ipc.Dial(a.socketPath)
		if err != nil {
			return nil, fmt.Errorf("daemon not reachable at %s: %w", a.socketPath, err)
		}
		return c, nil
	}
}

// putRPC returns a healthy client to the pool, or closes it if the pool is full.
func (a *App) putRPC(c *ipc.Client) {
	select {
	case a.pool <- c:
	default:
		_ = c.Close()
	}
}

// drainPool closes and discards all pooled connections (e.g. after daemon restart).
func (a *App) drainPool() {
	for {
		select {
		case c := <-a.pool:
			_ = c.Close()
		default:
			return
		}
	}
}

func (a *App) call(method string, params, result any) error {
	c, err := a.rpc()
	if err != nil {
		return err
	}
	if err := c.Call(method, params, result); err != nil {
		_ = c.Close()
		// One-shot reconnect on transport errors.
		c2, derr := ipc.Dial(a.socketPath)
		if derr != nil {
			return err
		}
		if err2 := c2.Call(method, params, result); err2 != nil {
			_ = c2.Close()
			return err2
		}
		a.putRPC(c2)
		return nil
	}
	a.putRPC(c)
	return nil
}

// ---- Public methods (bound to the frontend) ----

func (a *App) AppVersion() string {
	return version.Version
}

func (a *App) Status() (ipc.StatusResult, error) {
	var out ipc.StatusResult
	err := a.call(ipc.MethodStatus, nil, &out)
	return out, err
}

// Leaks lists connections that bypass a route rule (daemon/leaks.go).
func (a *App) Leaks() (ipc.LeaksResult, error) {
	var out ipc.LeaksResult
	err := a.call(ipc.MethodLeaksList, nil, &out)
	return out, err
}

// Challenges lists visited sites that ask for a bot check (Cloudflare, AWS
// WAF), and the rules that block one (daemon/challengewatch.go).
func (a *App) Challenges() (ipc.ChallengesResult, error) {
	var out ipc.ChallengesResult
	err := a.call(ipc.MethodChallengesList, nil, &out)
	return out, err
}

// Calls reports which way Google Meet and Teams call media goes
// (daemon/calls.go). check starts a new measurement; poll until Checking is
// false. The switches are settings (ipc.SettingCallsMeet, SettingCallsTeams).
func (a *App) Calls(check bool) (ipc.CallsResult, error) {
	var out ipc.CallsResult
	err := a.call(ipc.MethodCallsStatus, ipc.CallsStatusParams{Check: check}, &out)
	return out, err
}

// SetPower sets the power switch: "on", "blocks-only" or "off".
func (a *App) SetPower(mode string) error {
	return a.call(ipc.MethodPowerSet, ipc.PowerSetParams{Mode: mode}, nil)
}

func (a *App) ListRules() ([]ipc.RuleDTO, error) {
	var out []ipc.RuleDTO
	err := a.call(ipc.MethodRulesList, nil, &out)
	return out, err
}

// PublicIP returns the public egress identity for the system default
// route — what sites see for traffic that matches no rule.
func (a *App) PublicIP() (ipc.ExitIPResult, error) {
	var out ipc.ExitIPResult
	err := a.call(ipc.MethodPublicIP, nil, &out)
	return out, err
}

// RuleExitIP probes the public egress identity for a single rule's
// interface (the IP/location its matched traffic appears to come from).
func (a *App) RuleExitIP(ruleID int64) (ipc.ExitIPResult, error) {
	var out ipc.ExitIPResult
	err := a.call(ipc.MethodRuleExitIP, ipc.RuleExitIPParams{RuleID: ruleID}, &out)
	return out, err
}

// AddRule creates a rule. ackExits confirms routing through a subscription
// whose nodes leave from several exit IPs; without it the daemon refuses
// such a rule with an error starting "multi-exit:".
func (a *App) AddRule(pattern, action, iface string, enabled, ackExits bool) (ipc.RuleDTO, error) {
	var out ipc.RuleDTO
	err := a.call(ipc.MethodRulesAdd, ipc.RulesAddParams{
		Pattern: pattern, Action: action, Interface: iface, Enabled: enabled, AckExits: ackExits,
	}, &out)
	return out, err
}

func (a *App) UpdateRule(id int64, pattern, action, iface string, enabled, ackExits bool) error {
	return a.call(ipc.MethodRulesUpdate, ipc.RulesUpdateParams{
		ID: id, Pattern: pattern, Action: action, Interface: iface, Enabled: enabled, AckExits: ackExits,
	}, nil)
}

func (a *App) DeleteRule(id int64) error {
	return a.call(ipc.MethodRulesDelete, ipc.RulesDeleteParams{ID: id}, nil)
}

// BulkUpdateRules retargets every rule in ids to the same
// (action, iface) pair. Action is "block" or "route"; iface must be
// empty for block and non-empty for route. The daemon validates the
// combination once before touching any row, so a malformed call leaves
// the rule list unchanged.
func (a *App) BulkUpdateRules(ids []int64, action, iface string, ackExits bool) (ipc.GroupsBulkResult, error) {
	var out ipc.GroupsBulkResult
	err := a.call(ipc.MethodRulesBulkUpdate, ipc.RulesBulkUpdateParams{
		IDs: ids, Action: action, Interface: iface, AckExits: ackExits,
	}, &out)
	return out, err
}

// BulkSetRulesEnabled enables or disables every rule in ids.
func (a *App) BulkSetRulesEnabled(ids []int64, enabled bool) (ipc.GroupsBulkResult, error) {
	var out ipc.GroupsBulkResult
	err := a.call(ipc.MethodRulesBulkSetEnabled, ipc.RulesBulkSetEnabledParams{IDs: ids, Enabled: enabled}, &out)
	return out, err
}

// BulkDeleteRules deletes every rule in ids.
func (a *App) BulkDeleteRules(ids []int64) (ipc.GroupsBulkResult, error) {
	var out ipc.GroupsBulkResult
	err := a.call(ipc.MethodRulesBulkDelete, ipc.RulesBulkDeleteParams{IDs: ids}, &out)
	return out, err
}

// BulkRestoreRules re-creates rules just deleted (Undo). ackSubs names the
// multi-exit subscriptions the user confirmed after a "multi-exit:" refusal.
func (a *App) BulkRestoreRules(rules []ipc.RuleRestoreItem, ackSubs []string) (ipc.RulesBulkRestoreResult, error) {
	var out ipc.RulesBulkRestoreResult
	err := a.call(ipc.MethodRulesBulkRestore, ipc.RulesBulkRestoreParams{Rules: rules, AckSubs: ackSubs}, &out)
	return out, err
}

func (a *App) GetSetting(key, def string) (string, error) {
	var out struct {
		Value string `json:"value"`
	}
	err := a.call(ipc.MethodSettingsGet, ipc.SettingsGetParams{Key: key, Default: def}, &out)
	return out.Value, err
}

func (a *App) SetSetting(key, value string) error {
	return a.call(ipc.MethodSettingsSet, ipc.SettingsSetParams{Key: key, Value: value}, nil)
}

func (a *App) RecentLogs(limit int, filter string) ([]ipc.LogDTO, error) {
	var out []ipc.LogDTO
	err := a.call(ipc.MethodLogsRecent, ipc.LogsRecentParams{Limit: limit, Filter: filter}, &out)
	return out, err
}

func (a *App) ClearLogs() error {
	return a.call(ipc.MethodLogsClear, nil, nil)
}

// TailLog returns the last lines of a daemon-side text log (source is
// "daemon", "xray-error" or "xray-access"), optionally filtered by grep.
func (a *App) TailLog(source string, lines int, grep string) (ipc.LogsTailDTO, error) {
	var out ipc.LogsTailDTO
	err := a.call(ipc.MethodLogsTail, ipc.LogsTailParams{Source: source, Lines: lines, Grep: grep}, &out)
	return out, err
}

// RevealLog shows a log file in Finder. Local to the UI process; the
// files are world-readable so no daemon round trip is needed.
func (a *App) RevealLog(path string) error {
	if !filepath.IsAbs(path) || !strings.HasSuffix(path, ".log") {
		return fmt.Errorf("not a log path: %s", path)
	}
	return exec.Command("open", "-R", path).Run()
}

// UsageStats returns per-bucket proxied-traffic byte totals between two
// unix-second timestamps, grouped by dimension ("group", "domain", or
// "proxy"). Only SOCKS/xray-proxied traffic is counted — DNS-only and
// kernel-routed bytes never reach the daemon.
func (a *App) UsageStats(fromUnix, toUnix int64, dimension string, bucketSecs int64) ([]ipc.UsagePointDTO, error) {
	var out []ipc.UsagePointDTO
	err := a.call(ipc.MethodUsageQuery, ipc.UsageQueryParams{
		FromUnix:   fromUnix,
		ToUnix:     toUnix,
		Dimension:  dimension,
		BucketSecs: bucketSecs,
	}, &out)
	return out, err
}

func (a *App) ActiveRoutes() ([]ipc.ActiveRouteDTO, error) {
	var out []ipc.ActiveRouteDTO
	err := a.call(ipc.MethodRoutesActive, nil, &out)
	return out, err
}

func (a *App) Interfaces() ([]ipc.InterfaceDTO, error) {
	var out []ipc.InterfaceDTO
	err := a.call(ipc.MethodInterfacesList, nil, &out)
	return out, err
}

func (a *App) SystemDNSStatus() (ipc.SystemDNSStatus, error) {
	var out ipc.SystemDNSStatus
	err := a.call(ipc.MethodSystemDNSStatus, nil, &out)
	return out, err
}

func (a *App) ActivateSystemDNS() (ipc.SystemDNSStatus, error) {
	var out ipc.SystemDNSStatus
	err := a.call(ipc.MethodSystemDNSActivate, nil, &out)
	return out, err
}

func (a *App) DeactivateSystemDNS() (ipc.SystemDNSStatus, error) {
	var out ipc.SystemDNSStatus
	err := a.call(ipc.MethodSystemDNSDeactivate, nil, &out)
	return out, err
}

func (a *App) SystemRoutes() ([]ipc.SystemRouteDTO, error) {
	var out []ipc.SystemRouteDTO
	err := a.call(ipc.MethodSystemRoutesList, nil, &out)
	return out, err
}

func (a *App) Groups() ([]ipc.GroupDTO, error) {
	var out []ipc.GroupDTO
	err := a.call(ipc.MethodGroupsList, nil, &out)
	return out, err
}

func (a *App) ApplyGroup(key, action, iface string, enabled, ackExits bool) (ipc.GroupsApplyResult, error) {
	var out ipc.GroupsApplyResult
	err := a.call(ipc.MethodGroupsApply, ipc.GroupsApplyParams{
		Key: key, Action: action, Interface: iface, Enabled: enabled, AckExits: ackExits,
	}, &out)
	return out, err
}

// SyncGroup tops up an already-applied group with the patterns it has
// gained since (an app update adding domains to the curated list). Only
// missing patterns are inserted, reusing the action/interface of the
// group's existing rules unless action is given as an override.
func (a *App) SyncGroup(key, action, iface string, ackExits bool) (ipc.GroupsApplyResult, error) {
	var out ipc.GroupsApplyResult
	err := a.call(ipc.MethodGroupsSync, ipc.GroupsSyncParams{
		Key: key, Action: action, Interface: iface, AckExits: ackExits,
	}, &out)
	return out, err
}

// SyncGroupPatterns syncs only the given missing patterns of a group,
// reusing its existing rules' action/interface; the rest stay on offer.
func (a *App) SyncGroupPatterns(key string, patterns []string, ackExits bool) (ipc.GroupsApplyResult, error) {
	var out ipc.GroupsApplyResult
	err := a.call(ipc.MethodGroupsSync, ipc.GroupsSyncParams{
		Key: key, Patterns: patterns, AckExits: ackExits,
	}, &out)
	return out, err
}

// GroupsSyncTagPatterns adds only the given new geosite patterns to a
// geosite-sourced group's definition.
func (a *App) GroupsSyncTagPatterns(key string, patterns []string) error {
	return a.call(ipc.MethodGroupsSyncTag, ipc.GroupsSyncTagParams{Key: key, Patterns: patterns}, nil)
}

// IgnoreGroupPatterns stops offering some of a group's new patterns for
// sync, or with restore puts them back on offer.
func (a *App) IgnoreGroupPatterns(key string, patterns []string, restore bool) error {
	return a.call(ipc.MethodGroupsSyncIgnore, ipc.GroupsSyncIgnoreParams{
		Key: key, Patterns: patterns, Restore: restore,
	}, nil)
}

// RefreshDynamicGroups re-fetches the vendor feeds behind dynamic groups
// (Google's published IP ranges) and reconciles any rules those groups own.
// The daemon also does this on a timer; this is the manual path.
func (a *App) RefreshDynamicGroups() ([]ipc.DynamicGroupDTO, error) {
	var out []ipc.DynamicGroupDTO
	err := a.call(ipc.MethodGroupsRefresh, nil, &out)
	return out, err
}

func (a *App) GroupIcon(key string) (ipc.GroupIconDTO, error) {
	var out ipc.GroupIconDTO
	err := a.call(ipc.MethodGroupsIcon, ipc.GroupsIconParams{Key: key}, &out)
	return out, err
}

// DeleteGroupRules deletes every rule whose pattern matches one of the
// group's canonical patterns. Hand-edited rules drop out of group
// membership and aren't touched.
func (a *App) DeleteGroupRules(key string) (ipc.GroupsBulkResult, error) {
	var out ipc.GroupsBulkResult
	err := a.call(ipc.MethodGroupsDeleteRules, ipc.GroupsDeleteRulesParams{Key: key}, &out)
	return out, err
}

// SetGroupEnabled flips enabled on every rule belonging to the group.
// Same matching rule as DeleteGroupRules.
func (a *App) SetGroupEnabled(key string, enabled bool) (ipc.GroupsBulkResult, error) {
	var out ipc.GroupsBulkResult
	err := a.call(ipc.MethodGroupsSetEnabled, ipc.GroupsSetEnabledParams{Key: key, Enabled: enabled}, &out)
	return out, err
}

// ---- Custom groups ----

// AddCustomGroup creates a user-defined group. Key may be empty — the
// daemon derives a "custom:"-prefixed slug from displayName.
func (a *App) AddCustomGroup(key, displayName, description string, patterns []string, color string) (ipc.GroupDTO, error) {
	var out ipc.GroupDTO
	err := a.call(ipc.MethodGroupsAdd, ipc.GroupsAddParams{
		Key: key, DisplayName: displayName, Description: description, Patterns: patterns, Color: color,
	}, &out)
	return out, err
}

// UpdateCustomGroup edits a custom group, matched by its key.
func (a *App) UpdateCustomGroup(key, displayName, description string, patterns []string, color string) error {
	return a.call(ipc.MethodGroupsUpdate, ipc.GroupsUpdateParams{
		Key: key, DisplayName: displayName, Description: description, Patterns: patterns, Color: color,
	}, nil)
}

// DeleteCustomGroup removes a custom group definition. When deleteRules is
// true, rules created from its patterns are purged too.
func (a *App) DeleteCustomGroup(key string, deleteRules bool) (ipc.GroupsBulkResult, error) {
	var out ipc.GroupsBulkResult
	err := a.call(ipc.MethodGroupsDelete, ipc.GroupsDeleteParams{Key: key, DeleteRules: deleteRules}, &out)
	return out, err
}

// ---- Export / Import ----

// Export builds an encrypted bundle from the selection and returns it
// (base64) for the caller to write to a file.
func (a *App) Export(sel ipc.ExportSelection, passphrase string) (ipc.ExportResult, error) {
	var out ipc.ExportResult
	err := a.call(ipc.MethodExport, ipc.ExportParams{Selection: sel, Passphrase: passphrase}, &out)
	return out, err
}

// Import decrypts a base64 bundle blob and applies it (skip-existing).
func (a *App) Import(blob, passphrase string) (ipc.ImportResult, error) {
	var out ipc.ImportResult
	err := a.call(ipc.MethodImport, ipc.ImportParams{Blob: blob, Passphrase: passphrase}, &out)
	return out, err
}

// SaveExportFile writes a base64 export blob to a user-chosen path via a
// native save dialog. Returns the chosen path, or "" if the user cancelled.
// blobB64 is what Export returned; suggestedName is its Filename.
func (a *App) SaveExportFile(blobB64, suggestedName string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(blobB64)
	if err != nil {
		return "", err
	}
	if suggestedName == "" {
		suggestedName = "em-wall-export.embackup"
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:                "Export em-wall rules",
		DefaultFilename:      suggestedName,
		CanCreateDirectories: true,
		Filters: []runtime.FileFilter{
			{DisplayName: "em-wall backup (*.embackup)", Pattern: "*.embackup"},
		},
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil // cancelled
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// ReadImportFile prompts for a backup file via a native open dialog and
// returns its contents base64-encoded, ready to pass to Import. Returns ""
// (no error) if the user cancelled the dialog.
func (a *App) ReadImportFile() (string, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Import em-wall rules",
		Filters: []runtime.FileFilter{
			{DisplayName: "em-wall backup (*.embackup)", Pattern: "*.embackup"},
		},
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil // cancelled
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

// ---- Proxies ----

func (a *App) ListProxies() ([]ipc.ProxyDTO, error) {
	var out []ipc.ProxyDTO
	err := a.call(ipc.MethodProxiesList, nil, &out)
	return out, err
}

func (a *App) AddProxy(name, protocol, host string, port int, username, password string) (ipc.ProxyDTO, error) {
	var out ipc.ProxyDTO
	err := a.call(ipc.MethodProxiesAdd, ipc.ProxiesAddParams{
		Name: name, Protocol: protocol, Host: host, Port: port,
		Username: username, Password: password,
	}, &out)
	return out, err
}

// UpdateProxy updates the stored proxy. Pass an empty password string to
// keep the existing password unchanged.
func (a *App) UpdateProxy(id int64, name, protocol, host string, port int, username, password string) error {
	return a.call(ipc.MethodProxiesUpdate, ipc.ProxiesUpdateParams{
		ID: id, Name: name, Protocol: protocol, Host: host, Port: port,
		Username: username, Password: password,
	}, nil)
}

func (a *App) DeleteProxy(id int64) error {
	return a.call(ipc.MethodProxiesDelete, ipc.ProxiesDeleteParams{ID: id}, nil)
}

func (a *App) TestProxy(id int64) (ipc.ProxiesTestResult, error) {
	var out ipc.ProxiesTestResult
	err := a.call(ipc.MethodProxiesTest, ipc.ProxiesTestParams{ID: id}, &out)
	return out, err
}

// ---- Xray ----
//
// Each entry is a single xray-core outbound (the user writes the JSON
// directly). The supervisor in the daemon assembles all enabled
// entries into one composite config and runs xray as a subprocess; a
// rule with Interface = "xray:NAME" routes traffic through entry NAME.

func (a *App) XrayStatus() (ipc.XrayStatus, error) {
	var out ipc.XrayStatus
	err := a.call(ipc.MethodXrayStatus, nil, &out)
	return out, err
}

func (a *App) ListXray() ([]ipc.XrayDTO, error) {
	var out []ipc.XrayDTO
	err := a.call(ipc.MethodXrayList, nil, &out)
	return out, err
}

func (a *App) AddXray(name, outbound string, enabled bool, dialer string, mux bool, fragment *ipc.XrayFragment) (ipc.XrayDTO, error) {
	var out ipc.XrayDTO
	err := a.call(ipc.MethodXrayAdd, ipc.XrayAddParams{
		Name: name, Outbound: outbound, Enabled: enabled, Dialer: dialer, Mux: mux, Fragment: fragment,
	}, &out)
	return out, err
}

func (a *App) UpdateXray(id int64, name, outbound string, enabled bool, dialer string, mux bool, fragment *ipc.XrayFragment) error {
	return a.call(ipc.MethodXrayUpdate, ipc.XrayUpdateParams{
		ID: id, Name: name, Outbound: outbound, Enabled: enabled, Dialer: dialer, Mux: mux, Fragment: fragment,
	}, nil)
}

func (a *App) DeleteXray(id int64) error {
	return a.call(ipc.MethodXrayDelete, ipc.XrayDeleteParams{ID: id}, nil)
}

func (a *App) SetXrayEnabled(id int64, enabled bool) error {
	return a.call(ipc.MethodXraySetEnabled, ipc.XraySetEnabledParams{ID: id, Enabled: enabled}, nil)
}

// BulkXrayDialer edits the Dialer of every entry in ids at once. mode is
// "replace", "add" or "remove"; the daemon validates the whole batch and
// writes it atomically with a single xray reconcile.
func (a *App) BulkXrayDialer(ids []int64, mode, dialer string) (ipc.XrayBulkDialerResult, error) {
	var out ipc.XrayBulkDialerResult
	err := a.call(ipc.MethodXrayBulkDialer, ipc.XrayBulkDialerParams{IDs: ids, Mode: mode, Dialer: dialer}, &out)
	return out, err
}

// ---------- outbound sets ----------
//
// A set bundles several xray entries / proxies under one name; a rule
// binds to it as "xrayset:NAME" and follows the set's membership from
// then on, so editing the set updates every rule that uses it.

func (a *App) ListXraySets() ([]ipc.XraySetDTO, error) {
	var out []ipc.XraySetDTO
	err := a.call(ipc.MethodXraySetsList, nil, &out)
	return out, err
}

// AddXraySet creates a set. members are typed refs in fallback order
// ("xray:hk-01", "proxy:office").
func (a *App) AddXraySet(name string, members []string, enabled bool) (ipc.XraySetDTO, error) {
	var out ipc.XraySetDTO
	err := a.call(ipc.MethodXraySetsAdd, ipc.XraySetAddParams{
		Name: name, Members: members, Enabled: enabled,
	}, &out)
	return out, err
}

func (a *App) UpdateXraySet(id int64, name string, members []string, enabled bool) error {
	return a.call(ipc.MethodXraySetsUpdate, ipc.XraySetUpdateParams{
		ID: id, Name: name, Members: members, Enabled: enabled,
	}, nil)
}

func (a *App) DeleteXraySet(id int64) error {
	return a.call(ipc.MethodXraySetsDelete, map[string]any{"id": id}, nil)
}

func (a *App) SetXraySetEnabled(id int64, enabled bool) error {
	return a.call(ipc.MethodXraySetsSetEnabled, map[string]any{"id": id, "enabled": enabled}, nil)
}

// XrayRouting returns the user's saved global routing-rules JSON
// (a JSON array; empty string when never set).
func (a *App) XrayRouting() (ipc.XrayRoutingResult, error) {
	var out ipc.XrayRoutingResult
	err := a.call(ipc.MethodXrayGetRouting, nil, &out)
	return out, err
}

// SetXrayRouting validates and persists rules (a JSON array). Pass ""
// or "[]" to clear. Triggers an xray reconcile/restart on success.
func (a *App) SetXrayRouting(rules string) error {
	return a.call(ipc.MethodXraySetRouting, ipc.XraySetRoutingParams{Rules: rules}, nil)
}

// ParseXrayLink converts a vless://, vmess://, trojan://, or ss://
// share URI into a name + outbound JSON the user can drop into an
// entry. Errors are surfaced verbatim to the UI.
func (a *App) ParseXrayLink(link string) (ipc.XrayParseLinkResult, error) {
	var out ipc.XrayParseLinkResult
	err := a.call(ipc.MethodXrayParseLink, ipc.XrayParseLinkParams{Link: link}, &out)
	return out, err
}

// XrayShareLink exports entry id as a share URI (vless://, vmess://,
// trojan://, ss://). For a master the link is only its own server.
func (a *App) XrayShareLink(id int64) (ipc.XrayShareLinkResult, error) {
	var out ipc.XrayShareLinkResult
	err := a.call(ipc.MethodXrayShareLink, ipc.XrayShareLinkParams{ID: id}, &out)
	return out, err
}

// TestXray dials Target through the entry's local SOCKS5 inbound to
// check reachability. target is "host:port"; pass "" to use the
// daemon default (1.1.1.1:443).
func (a *App) TestXray(id int64, target string) (ipc.XrayTestResult, error) {
	var out ipc.XrayTestResult
	err := a.call(ipc.MethodXrayTest, ipc.XrayTestParams{ID: id, Target: target}, &out)
	return out, err
}

// XrayObservatory returns the raw `xray api bi` JSON (balancer health +
// current fastest node per master dialer). Empty when no dialer slots run.
func (a *App) XrayObservatory() (ipc.XrayObservatoryResult, error) {
	var out ipc.XrayObservatoryResult
	err := a.call(ipc.MethodXrayObservatory, nil, &out)
	return out, err
}

// HealthStats returns proxied-connection health over the daemon's rolling
// window (setup latency, failures by cause, per-upstream standing, xray
// restarts vs live applies, parked pool nodes).
func (a *App) HealthStats() (ipc.HealthStatsDTO, error) {
	var out ipc.HealthStatsDTO
	err := a.call(ipc.MethodHealthStats, nil, &out)
	return out, err
}

// HealthPools returns each master dialer pool's per-node health timeline
// over the last windowSec seconds (≤ 0 = all the daemon keeps). master
// narrows it to the pool that master rides on; "" = every pool.
func (a *App) HealthPools(master string, windowSec int) ([]ipc.PoolTimelineDTO, error) {
	var out []ipc.PoolTimelineDTO
	err := a.call(ipc.MethodHealthPools, ipc.HealthPoolsParams{Master: master, WindowSec: windowSec}, &out)
	return out, err
}

// ---- Xray subscriptions ----

// SetXraySubStrategy sets how pools drawing on a subscription switch
// between its nodes: "auto", "stable", "agile" or "manual".
func (a *App) SetXraySubStrategy(id int64, strategy string) error {
	return a.call(ipc.MethodXraySubSetStrategy, ipc.XraySubSetStrategyParams{ID: id, Strategy: strategy}, nil)
}

// SetXraySubNodePinned pins or unpins one node for a manual pool; an empty
// fingerprint with pinned=false clears every pin.
func (a *App) SetXraySubNodePinned(subID int64, fingerprint string, pinned bool) error {
	return a.call(ipc.MethodXraySubSetNodePinned, ipc.XraySubSetNodePinnedParams{SubID: subID, Fingerprint: fingerprint, Pinned: pinned}, nil)
}

// XraySubExits returns every subscription's exit-IP verdict
// (docs/xray-sub-exit.md).
func (a *App) XraySubExits() ([]ipc.XraySubExitDTO, error) {
	var out []ipc.XraySubExitDTO
	err := a.call(ipc.MethodXraySubExits, nil, &out)
	return out, err
}

// AckXraySubExits accepts a subscription's current exit IPs.
func (a *App) AckXraySubExits(id int64) ([]ipc.XraySubExitDTO, error) {
	var out []ipc.XraySubExitDTO
	err := a.call(ipc.MethodXraySubAckExits, ipc.XraySubExitIDParams{ID: id}, &out)
	return out, err
}

// CheckXraySubExits starts measuring a subscription's exits now (0 = all)
// and returns the current verdicts with Checking set.
func (a *App) CheckXraySubExits(id int64) ([]ipc.XraySubExitDTO, error) {
	var out []ipc.XraySubExitDTO
	err := a.call(ipc.MethodXraySubCheckExits, ipc.XraySubExitIDParams{ID: id}, &out)
	return out, err
}

func (a *App) ListXraySubs() ([]ipc.XraySubDTO, error) {
	var out []ipc.XraySubDTO
	err := a.call(ipc.MethodXraySubList, nil, &out)
	return out, err
}

func (a *App) AddXraySub(name, url, userAgent string, intervalSec, nodeCap int, enabled bool) (ipc.XraySubDTO, error) {
	var out ipc.XraySubDTO
	err := a.call(ipc.MethodXraySubAdd, ipc.XraySubAddParams{
		Name: name, URL: url, UserAgent: userAgent,
		IntervalSec: intervalSec, NodeCap: nodeCap, Enabled: enabled,
	}, &out)
	return out, err
}

func (a *App) UpdateXraySub(id int64, name, url, userAgent string, intervalSec, nodeCap int, enabled bool) error {
	return a.call(ipc.MethodXraySubUpdate, ipc.XraySubUpdateParams{
		ID: id, Name: name, URL: url, UserAgent: userAgent,
		IntervalSec: intervalSec, NodeCap: nodeCap, Enabled: enabled,
	}, nil)
}

func (a *App) DeleteXraySub(id int64) error {
	return a.call(ipc.MethodXraySubDelete, ipc.XraySubDeleteParams{ID: id}, nil)
}

func (a *App) SetXraySubEnabled(id int64, enabled bool) error {
	return a.call(ipc.MethodXraySubSetEnabled, ipc.XraySubSetEnabledParams{ID: id, Enabled: enabled}, nil)
}

// RefreshXraySub fetches a subscription now. Pass id 0 to refresh all
// enabled subscriptions.
func (a *App) RefreshXraySub(id int64) (ipc.XraySubRefreshResult, error) {
	var out ipc.XraySubRefreshResult
	err := a.call(ipc.MethodXraySubRefresh, ipc.XraySubRefreshParams{ID: id}, &out)
	return out, err
}

func (a *App) XraySubNodes(subID int64) ([]ipc.XraySubNodeDTO, error) {
	var out []ipc.XraySubNodeDTO
	err := a.call(ipc.MethodXraySubNodes, ipc.XraySubNodesParams{SubID: subID}, &out)
	return out, err
}

func (a *App) SetXraySubNodeDisabled(subID int64, fingerprint string, disabled bool) error {
	return a.call(ipc.MethodXraySubSetNodeDisabled, ipc.XraySubSetNodeDisabledParams{
		SubID: subID, Fingerprint: fingerprint, Disabled: disabled,
	}, nil)
}

// ImportXraySubNode promotes one node of a subscription's pool into a
// standalone xray entry, which rules and outbound sets can then target by
// name. Pass an empty name to have one derived from the node's own.
func (a *App) ImportXraySubNode(subID int64, fingerprint, name string) (ipc.XrayDTO, error) {
	var out ipc.XrayDTO
	err := a.call(ipc.MethodXraySubImportNode, ipc.XraySubImportNodeParams{
		SubID: subID, Fingerprint: fingerprint, Name: name,
	}, &out)
	return out, err
}

// ---- Install / uninstall (local, no daemon needed) ----
//
// These methods don't go over IPC — they manipulate the host directly
// from the unprivileged UI process via osascript admin escalation. The
// frontend uses InstallStatus to gate the install panel and the
// uninstall section in Settings.

// InstallStatus reports what's on disk and whether the LaunchDaemon
// is running. Polled by the UI; cheap.
func (a *App) InstallStatus() installer.Status {
	return installer.Probe(a.ctx)
}

// IsPackaged is true when this app build embedded the daemon binary.
// Plain `wails dev` builds return false — the install panel hides
// itself in that case so devs aren't told to run an install that
// would fail.
func (a *App) IsPackaged() bool {
	return installer.IsPackaged()
}

// Install runs the privileged install script. Surfaces user-cancelled
// prompts as the literal string "cancelled" so the frontend can
// distinguish them from real errors.
func (a *App) Install() error {
	if err := installer.Install(a.ctx); err != nil {
		if installer.IsCancelled(err) {
			return fmt.Errorf("cancelled")
		}
		return err
	}
	return nil
}

// Uninstall runs the privileged uninstall script. Before tearing the
// daemon down, it asks the still-running daemon to restore the system
// DNS settings — otherwise removing the daemon while every network
// service has 127.0.0.1 as its resolver would brick DNS for the whole
// machine. Best-effort: if the daemon isn't reachable (e.g. already
// crashed), the uninstall proceeds anyway.
func (a *App) Uninstall(purge bool) error {
	var sys ipc.SystemDNSStatus
	if err := a.call(ipc.MethodSystemDNSStatus, nil, &sys); err == nil && sys.Active {
		var out ipc.SystemDNSStatus
		_ = a.call(ipc.MethodSystemDNSDeactivate, nil, &out)
	}

	if err := installer.Uninstall(a.ctx, purge); err != nil {
		if installer.IsCancelled(err) {
			return fmt.Errorf("cancelled")
		}
		return err
	}
	// Drop all pooled connections — the daemon (and its socket) are gone
	// now, so any cached connection would block on the next call.
	a.drainPool()
	return nil
}

// UpdateInfo is returned by CheckForUpdate.
type UpdateInfo struct {
	HasUpdate   bool   `json:"hasUpdate"`
	Version     string `json:"version"`     // latest tag, e.g. "v1.2.3"
	URL         string `json:"url"`         // GitHub release page
	DownloadURL string `json:"downloadUrl"` // .dmg asset, "" if none published
	Size        int64  `json:"size"`        // .dmg size in bytes, 0 if unknown
	// Downloaded is how much of this release's .dmg is already in the
	// update cache from an earlier attempt (== Size when complete), so
	// the banner can offer "Resume" instead of starting over.
	Downloaded int64 `json:"downloaded"`
}

// CheckForUpdate fetches the latest GitHub release and compares it with
// the running version. Returns HasUpdate=false when running a dev build,
// when the fetch fails, or when already on the latest version.
func (a *App) CheckForUpdate() UpdateInfo {
	current := version.Version
	if current == "" || current == "dev" {
		return UpdateInfo{}
	}
	release, err := update.Latest(context.Background(), current)
	if err != nil || !update.Newer(release.Tag, current) {
		return UpdateInfo{}
	}
	info := UpdateInfo{HasUpdate: true, Version: release.Tag, URL: release.URL}
	if asset, ok := release.DMG(); ok {
		t := updateTarget{
			Version: release.Tag,
			URL:     asset.URL,
			Size:    asset.Size,
			Digest:  asset.Digest,
		}
		a.rememberUpdateTarget(t)
		info.DownloadURL = t.URL
		info.Size = t.Size
		info.Downloaded = cachedUpdateBytes(t)
	}
	return info
}

// DownloadAndApplyUpdate downloads the release .dmg from downloadURL,
// then hands off to a detached swap script and quits the app so the new
// bundle can replace the running one in place. On success the app exits
// (this method does not return to the frontend); the new app relaunches
// itself. The bundled daemon is updated separately — the relaunched app
// reports a newer version than the running daemon, which trips the
// existing "reinstall daemon" banner.
//
// The download lands in a persistent cache (see update_download.go): it
// resumes from whatever an earlier attempt or app run left behind, retries
// transient failures on its own, and is skipped entirely once a verified
// .dmg is already there.
//
// Returns an error only when the download or mount fails before handoff;
// in that case the running app is untouched. Emits "update:progress"
// (0..1) and "update:retry" events for the UI.
func (a *App) DownloadAndApplyUpdate(downloadURL string) error {
	if downloadURL == "" {
		return fmt.Errorf("no downloadable build for this release — use View release to update manually")
	}
	if !installer.IsPackaged() {
		return fmt.Errorf("self-update only works in a packaged build")
	}
	// Verify we can locate the bundle before spending time on the download.
	if _, err := installer.AppBundlePath(); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(a.ctx)
	if !a.beginUpdateDownload(cancel) {
		cancel()
		return fmt.Errorf("an update download is already running")
	}
	defer a.endUpdateDownload()

	t := a.updateTargetFor(downloadURL)
	dmgPath, err := a.fetchUpdate(ctx, t)
	if err != nil {
		return err
	}

	if err := installer.ApplyAppUpdate(a.ctx, dmgPath); err != nil {
		// A dmg that won't mount or has no app in it is bad: drop it so
		// the next attempt fetches a fresh copy instead of reusing it.
		discardUpdate(dmgPath)
		return err
	}
	// Hand-off succeeded: the swap script is waiting on our PID. Quit so it
	// can replace the bundle and relaunch.
	runtime.Quit(a.ctx)
	return nil
}

// CancelUpdate stops an in-flight update download. What was downloaded
// so far stays in the cache, so the next DownloadAndApplyUpdate resumes.
func (a *App) CancelUpdate() {
	a.updMu.Lock()
	cancel := a.updCancel
	a.updMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// WaitForDaemon polls until the daemon answers Status() or the
// timeout elapses. Used by the UI right after Install completes — the
// LaunchDaemon takes a moment to come up and the user shouldn't see
// "daemon not reachable" in between.
func (a *App) WaitForDaemon(timeoutMs int) bool {
	if timeoutMs <= 0 {
		timeoutMs = 5000
	}
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	for time.Now().Before(deadline) {
		// Flush stale connections from the previous daemon instance before
		// each probe so we don't reuse a half-dead socket.
		a.drainPool()
		var out ipc.StatusResult
		if err := a.call(ipc.MethodStatus, nil, &out); err == nil {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

// ---- Geo data ----

func (a *App) GeoStatus() (ipc.GeoStatusResult, error) {
	var out ipc.GeoStatusResult
	err := a.call(ipc.MethodGeoStatus, nil, &out)
	return out, err
}

// GeoUpdate fetches geo files now; file "" = all of them.
func (a *App) GeoUpdate(file string) (ipc.GeoStatusResult, error) {
	var out ipc.GeoStatusResult
	err := a.call(ipc.MethodGeoUpdate, ipc.GeoUpdateParams{File: file}, &out)
	return out, err
}

func (a *App) GeoRollback() (ipc.GeoStatusResult, error) {
	var out ipc.GeoStatusResult
	err := a.call(ipc.MethodGeoRollback, nil, &out)
	return out, err
}

// ---- Group suggestions ----

func (a *App) SuggestList() ([]ipc.SuggestionDTO, error) {
	var out []ipc.SuggestionDTO
	err := a.call(ipc.MethodSuggestList, nil, &out)
	return out, err
}

// SuggestDismiss hides a suggestion: forever=false is "not now".
func (a *App) SuggestDismiss(tag string, forever bool) error {
	return a.call(ipc.MethodSuggestDismiss, ipc.SuggestDismissParams{Tag: tag, Forever: forever}, nil)
}

func (a *App) SuggestUndismiss(tag string) error {
	return a.call(ipc.MethodSuggestUndismiss, ipc.SuggestTagParams{Tag: tag}, nil)
}

// SuggestDismissed lists the tags dismissed with "never".
func (a *App) SuggestDismissed() ([]string, error) {
	var out []string
	err := a.call(ipc.MethodSuggestDismissed, nil, &out)
	return out, err
}

// SuggestAccept creates a custom group from a suggestion and returns its key.
func (a *App) SuggestAccept(p ipc.SuggestAcceptParams) (string, error) {
	var out string
	err := a.call(ipc.MethodSuggestAccept, p, &out)
	return out, err
}

func (a *App) SuggestSplit(p ipc.SuggestSplitParams) (ipc.SuggestSplitResult, error) {
	var out ipc.SuggestSplitResult
	err := a.call(ipc.MethodSuggestSplit, p, &out)
	return out, err
}

// GroupsSyncTag adds a geosite group's new tag patterns to its definition.
func (a *App) GroupsSyncTag(key string) error {
	return a.call(ipc.MethodGroupsSyncTag, ipc.GroupsSyncTagParams{Key: key}, nil)
}

// ---- World map ----

// MapPaths is what the map draws now. direct adds the connections apps make
// without a proxy.
func (a *App) MapPaths(direct bool) (ipc.MapPathsResult, error) {
	var out ipc.MapPathsResult
	err := a.call(ipc.MethodMapPaths, ipc.MapPathsParams{Direct: direct}, &out)
	return out, err
}

// MapHistory is the map's last 30 minutes; since (unix seconds) asks only
// for what came after it.
func (a *App) MapHistory(since int64) (ipc.MapHistoryResult, error) {
	var out ipc.MapHistoryResult
	err := a.call(ipc.MethodMapHistory, ipc.MapHistoryParams{Since: since}, &out)
	return out, err
}
