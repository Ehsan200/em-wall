// Package ipc is the wire protocol between the Wails UI and the daemon.
// Newline-framed JSON over a Unix socket. Each line is one Request or
// one Response.
package ipc

import "encoding/json"

const (
	DefaultSocketPath = "/var/run/em-wall.sock"
)

type Request struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *ErrorBody      `json:"error,omitempty"`
}

type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Method names. Keep this list as the single source of truth.
const (
	MethodStatus                 = "status"
	MethodRulesList              = "rules.list"
	MethodRulesAdd               = "rules.add"
	MethodRulesUpdate            = "rules.update"
	MethodRulesBulkUpdate        = "rules.bulk-update"
	MethodRulesBulkSetEnabled    = "rules.bulk-set-enabled"
	MethodRulesBulkDelete        = "rules.bulk-delete"
	MethodRulesBulkRestore       = "rules.bulk-restore"
	MethodRulesDelete            = "rules.delete"
	MethodSettingsGet            = "settings.get"
	MethodSettingsSet            = "settings.set"
	MethodLogsRecent             = "logs.recent"
	MethodLogsClear              = "logs.clear"
	MethodLogsTail               = "logs.tail" // tail of a text log file (daemon / xray)
	MethodRoutesActive           = "routes.active"
	MethodInterfacesList         = "interfaces.list"
	MethodReload                 = "reload"
	MethodSystemDNSStatus        = "system.dns.status"
	MethodSystemDNSActivate      = "system.dns.activate"
	MethodSystemDNSDeactivate    = "system.dns.deactivate"
	MethodSystemRoutesList       = "system.routes.list"
	MethodGroupsList             = "groups.list"
	MethodGroupsApply            = "groups.apply"
	MethodGroupsSync             = "groups.sync"        // top up an applied group with patterns added since
	MethodGroupsSyncIgnore       = "groups.sync-ignore" // stop (or restore) offering some of a group's new patterns
	MethodGroupsIcon             = "groups.icon"
	MethodGroupsDeleteRules      = "groups.delete-rules"
	MethodGroupsSetEnabled       = "groups.set-enabled"
	MethodGroupsAdd              = "groups.add"     // create a custom group def
	MethodGroupsUpdate           = "groups.update"  // edit a custom group def
	MethodGroupsDelete           = "groups.delete"  // remove a custom group def
	MethodGroupsRefresh          = "groups.refresh" // re-fetch dynamic groups' vendor feeds
	MethodExport                 = "portable.export"
	MethodImport                 = "portable.import"
	MethodProxiesList            = "proxies.list"
	MethodProxiesAdd             = "proxies.add"
	MethodProxiesUpdate          = "proxies.update"
	MethodProxiesDelete          = "proxies.delete"
	MethodProxiesTest            = "proxies.test"
	MethodXrayList               = "xray.list"
	MethodXrayAdd                = "xray.add"
	MethodXrayUpdate             = "xray.update"
	MethodXrayDelete             = "xray.delete"
	MethodXraySetEnabled         = "xray.setEnabled"
	MethodXrayBulkDialer         = "xray.bulkDialer" // edit the Dialer of many entries at once
	MethodXrayStatus             = "xray.status"
	MethodXrayGetRouting         = "xray.getRouting"
	MethodXraySetRouting         = "xray.setRouting"
	MethodXrayParseLink          = "xray.parseLink"
	MethodXrayShareLink          = "xray.shareLink" // entry → vless:// / vmess:// / trojan:// / ss:// URI
	MethodXrayTest               = "xray.test"
	MethodXrayObservatory        = "xray.observatory" // live balancer/winner status (raw `xray api bi`)
	MethodXraySubList            = "xraysub.list"
	MethodXraySubAdd             = "xraysub.add"
	MethodXraySubUpdate          = "xraysub.update"
	MethodXraySubDelete          = "xraysub.delete"
	MethodXraySubSetEnabled      = "xraysub.setEnabled"
	MethodXraySubRefresh         = "xraysub.refresh" // fetch now (ID, or 0 = all due)
	MethodXraySubNodes           = "xraysub.nodes"
	MethodXraySubSetNodeDisabled = "xraysub.setNodeDisabled"
	MethodXraySubImportNode      = "xraysub.importNode"    // promote one pool node to a standalone entry
	MethodXraySubSetStrategy     = "xraysub.setStrategy"   // pool switch strategy: auto/stable/agile/manual
	MethodXraySubSetNodePinned   = "xraysub.setNodePinned" // pin/unpin a node for a manual pool
	// Subscriptions as a rule exit ("xraysub:NAME"; docs/xray-sub-exit.md):
	// per-subscription exit-IP verdicts, accepting a multi-exit set, and
	// measuring now.
	MethodXraySubExits      = "xraysub.exits"
	MethodXraySubAckExits   = "xraysub.ackExits"
	MethodXraySubCheckExits = "xraysub.checkExits"
	// Outbound sets — a named, ordered bundle of xray entries / proxies a
	// rule can bind to as one unit ("xrayset:NAME"). Constants read
	// "XraySets*" (plural) to keep them clearly apart from
	// MethodXraySetEnabled, which toggles a single xray ENTRY.
	MethodXraySetsList       = "xrayset.list"
	MethodXraySetsAdd        = "xrayset.add"
	MethodXraySetsUpdate     = "xrayset.update"
	MethodXraySetsDelete     = "xrayset.delete"
	MethodXraySetsSetEnabled = "xrayset.setEnabled"
	MethodPublicIP           = "net.public-ip"
	MethodRuleExitIP         = "rules.exit-ip"
	MethodUsageQuery         = "usage.query"
	// MethodHealthStats reports proxied-connection health over a rolling
	// window: setup latency, failures by cause, per-upstream outcomes,
	// xray restarts vs live applies, parked pool nodes.
	MethodHealthStats = "health.stats"
	// MethodHealthPools reports each master dialer pool's health timeline:
	// per-node probe state, role and traffic over the last ~30 minutes.
	// Observation only — it exists to show how a pool actually behaves
	// (stable, or nodes dying and returning in waves) before any switching
	// strategy is tuned against it.
	MethodHealthPools = "health.pools"

	// Geo data (geosite/geoip .dat + DB-IP .mmdb): status, update, rollback.
	MethodGeoStatus   = "geo.status"
	MethodGeoUpdate   = "geo.update"   // fetch now; File "" = every file due or not
	MethodGeoRollback = "geo.rollback" // restore each file's .bak
	// Group suggestions from geosite tags seen in DNS traffic.
	MethodSuggestList      = "suggest.list"
	MethodSuggestDismiss   = "suggest.dismiss"   // "not now" or "never"
	MethodSuggestUndismiss = "suggest.undismiss" // drop a "never"
	MethodSuggestDismissed = "suggest.dismissed" // list "never" tags
	MethodSuggestAccept    = "suggest.accept"    // create the custom group (no rules)
	MethodSuggestSplit     = "suggest.split"     // move overlapping patterns out of custom groups
	MethodGroupsSyncTag    = "groups.sync-tag"   // add a geosite group's TagNew to its definition
	// World map: live proxied flows with geolocated hops.
	MethodMapPaths = "map.paths"
	// MethodMapHistory replays the last 30 minutes of proxied flows
	// (daemon/map_history.go). Params: MapHistoryParams, result: MapHistoryResult.
	MethodMapHistory = "map.history"
)

// HealthPoolsParams narrows health.pools. Master matches a pool's owner or
// any alias; empty = every pool. WindowSec ≤ 0 = the whole history.
type HealthPoolsParams struct {
	Master    string `json:"master,omitempty"`
	WindowSec int    `json:"windowSec,omitempty"`
}

// Pool timeline cell codes: one byte per sample in PoolNodeTimelineDTO.States.
const (
	PoolCellAlive   = 'A' // every ping in xray's window answered
	PoolCellFlaky   = 'F' // some pings in the window failed, at least one answered
	PoolCellDead    = 'D' // every ping in the window failed
	PoolCellUnknown = '?' // no pings yet (just loaded)
	PoolCellParked  = 'P' // parked by the daemon (left out of the pool)
	PoolCellAbsent  = ' ' // not a member of this pool at that moment
)

// Pool timeline role codes: one byte per sample in PoolNodeTimelineDTO.Roles.
const (
	PoolRoleFallback = 'f' // shortlist head / balancer fallbackTag; also carries traffic
	PoolRoleActive   = 'a' // shortlisted (or the slot is small enough that all carry)
	PoolRoleIdle     = 'i' // ranked out: only used if every active member fails
	PoolRoleUnranked = 'u' // no shortlist yet; leastLoad picks among all
	PoolRoleNone     = ' ' // not a member at that moment
)

// PoolTimelineDTO is one dialer pool's recent health history. Every
// per-sample series (Times, UplinkDown, and each node's States, Roles,
// RTTMs, UpBytes, DownBytes) has the same length, oldest first.
type PoolTimelineDTO struct {
	Master      string   `json:"master"`  // owning master
	Masters     []string `json:"masters"` // every master sharing the pool, owner first
	IntervalSec int      `json:"intervalSec"`
	Times       []int64  `json:"times"` // unix seconds
	// UplinkDown marks samples where no member answered at all — the
	// user's own link, not the nodes. They are left out of every stat.
	UplinkDown []bool `json:"uplinkDown"`

	// PickLosses counts the times every carrying member (fallback +
	// active) was dead at once while some other member answered: a real
	// outage the current selection walked into.
	PickLosses int `json:"pickLosses"`
	// Flappers is how many members flipped between up and down at least
	// twice in the window; ChurnPct the share that flipped at all.
	Flappers int     `json:"flappers"`
	ChurnPct float64 `json:"churnPct"`

	Nodes []PoolNodeTimelineDTO `json:"nodes"`

	// Strategy is the pool's effective switch strategy (stable / agile /
	// manual). StrategyAuto: chosen by the auto classifier, which says why
	// in StrategyReason, in effect since StrategySince (RFC3339).
	Strategy       string `json:"strategy"`
	StrategyAuto   bool   `json:"strategyAuto"`
	StrategyReason string `json:"strategyReason"`
	StrategySince  string `json:"strategySince"`

	// Swaps marks samples after which the daemon changed the pool's
	// shortlist (a live routing swap).
	Swaps []bool `json:"swaps"`
	// MasterRows is each master riding the pool, as the set ranking sees
	// it (probe + traffic verdicts), on the same time axis as the nodes —
	// so a master outage can be read against the node that carried it.
	MasterRows []PoolMasterTimelineDTO `json:"masterRows"`
}

// Master row cell codes: one byte per sample in PoolMasterTimelineDTO.States.
// A cell shows the worst state the master was in at any point during the
// interval, so a few-second outage between two samples still shows.
const (
	MasterCellOK      = 'O' // healthy
	MasterCellDemoted = 'X' // circuit breaker open: ranked last in its sets
	MasterCellDown    = 'D' // in an outage (failure streak): ranked behind healthy members
	MasterCellUnknown = '?' // not measured yet (no set uses it, or just started)
)

// PoolMasterTimelineDTO is one master's history over the pool window.
type PoolMasterTimelineDTO struct {
	Name   string `json:"name"`
	States string `json:"states"` // MasterCell* per sample

	// Outage starts and demotions in the window, from the tracker's own
	// edges (not the 10s samples, which can miss a short outage).
	Outages   int `json:"outages"`
	Demotions int `json:"demotions"`
	// Of those outages: how many began while a node carrying the pool
	// was answering its health checks (→ the master server or the path
	// past the node, not the pool), and how many began within a minute
	// of a shortlist swap (→ suspect our own routing change).
	OutagesCarrierUp int `json:"outagesCarrierUp"`
	OutagesNearSwap  int `json:"outagesNearSwap"`
}

// PoolNodeTimelineDTO is one pool member's history.
type PoolNodeTimelineDTO struct {
	Key       string  `json:"key"`
	Name      string  `json:"name"`
	Role      string  `json:"role"`   // role at the latest sample (PoolRole*)
	States    string  `json:"states"` // PoolCell* per sample
	Roles     string  `json:"roles"`  // PoolRole* per sample
	RTTMs     []int   `json:"rttMs"`  // average ping RTT in xray's window; 0 = none
	UpBytes   []int64 `json:"upBytes"`
	DownBytes []int64 `json:"downBytes"`

	UptimePct float64 `json:"uptimePct"` // of observed samples, answering (A or F)
	Flips     int     `json:"flips"`     // up↔down transitions
	AvgRTTMs  int     `json:"avgRttMs"`
	TotalUp   int64   `json:"totalUp"`
	TotalDown int64   `json:"totalDown"`
}

// HealthStatsDTO is the connection-health snapshot the dashboard polls.
// Latencies are histogram bin bounds in ms; -1 means no samples.
type HealthStatsDTO struct {
	WindowSec     int            `json:"windowSec"`
	Connections   int            `json:"connections"`
	Succeeded     int            `json:"succeeded"`
	Failed        map[string]int `json:"failed"` // cause → count
	SetupP50Ms    int64          `json:"setupP50Ms"`
	SetupP95Ms    int64          `json:"setupP95Ms"`
	ExtraAttempts int            `json:"extraAttempts"` // raced/fallback dials beyond the first
	Rebinds       int            `json:"rebinds"`       // destinations moved to another set member
	UDPFlows      int            `json:"udpFlows"`
	UDPSilent     int            `json:"udpSilent"`

	Upstreams []UpstreamHealthDTO `json:"upstreams"`

	XrayRestarts    int             `json:"xrayRestarts"`    // of a running process, since daemon start
	XrayLiveApplies int             `json:"xrayLiveApplies"` // config changes applied without restart
	ParkedNodes     []ParkedNodeDTO `json:"parkedNodes"`

	// CallStray lists call media (Google Meet, Microsoft Teams) that went
	// through a proxy over the last 24 hours while the service's calls were
	// supposed to go direct (MethodCallsStatus): media to an address outside
	// the ranges the service publishes.
	CallStray []CallStrayDTO `json:"callStray"`
}

// CallStrayDTO is one destination call media went through a proxy to.
type CallStrayDTO struct {
	Service  string `json:"service"` // "meet" or "teams"
	Dest     string `json:"dest"`    // a /24 range, or a Teams relay name
	Addr     string `json:"addr"`    // last destination seen, host:port
	Flows    int    `json:"flows"`
	LastSeen string `json:"lastSeen"` // RFC3339
}

// UpstreamHealthDTO is one proxy / xray entry's standing.
type UpstreamHealthDTO struct {
	Name        string  `json:"name"`
	Connections int     `json:"connections"` // chosen to carry, in the window
	Blamed      int     `json:"blamed"`      // failures attributed to it
	NoData      int     `json:"noData"`
	Cut         int     `json:"cut"`     // streams that broke off mid-way on its side (suspected)
	Stalled     int     `json:"stalled"` // streams the client gave up on while waiting for a reply
	SetupP50Ms  int64   `json:"setupP50Ms"`
	BreakerOpen bool    `json:"breakerOpen"`
	Suspect     bool    `json:"suspect"`     // down right now; back on its next success
	FailureRate float64 `json:"failureRate"` // breaker window, 0..1
	RTTMs       int64   `json:"rttMs"`       // last probe RTT; 0 = unknown
}

// ParkedNodeDTO is a subscription pool node taken out of rotation.
type ParkedNodeDTO struct {
	Name  string `json:"name"`
	Until string `json:"until"` // RFC3339
}

// Param/result payloads. Plain structs, json-tagged.

type StatusResult struct {
	Version string `json:"version"`
	Uptime  string `json:"uptime"`
	// UptimeSec is Uptime as whole seconds, so a UI polling every few
	// seconds can tick the counter locally instead of jumping between polls.
	UptimeSec         int64  `json:"uptimeSec"`
	BlockEncryptedDNS bool   `json:"blockEncryptedDns"`
	UpstreamDNS       string `json:"upstreamDns"`
	ListenAddr        string `json:"listenAddr"`
	RuleCount         int    `json:"ruleCount"`
	// UpdateAvailable is the newer release tag the daemon's background
	// check found, "" when up to date or not yet checked.
	UpdateAvailable string `json:"updateAvailable,omitempty"`
	// ExitWarnings names subscriptions rules route through whose exits
	// changed past what the user accepted (docs/xray-sub-exit.md).
	ExitWarnings []string `json:"exitWarnings,omitempty"`
	// Power is the power switch (MethodPowerSet): PowerOn,
	// PowerBlocksOnly or PowerOff.
	Power string `json:"power"`
	// Leaks counts connections the leak detector currently sees bypassing
	// a route rule (MethodLeaksList).
	Leaks int `json:"leaks"`
	// ChallengesBlocked counts sites whose bot check a rule blocks
	// (MethodChallengesList).
	ChallengesBlocked int `json:"challengesBlocked"`
}

// MethodLeaksList lists connections that go out directly although a route
// rule means them to be routed (daemon/leaks.go). Read from the system
// connection table; observation only. Result: LeaksResult.
const MethodLeaksList = "leaks.list"

// Leak kinds.
const (
	// LeakRouteMissing: the address is in an IP/CIDR route rule's range
	// but the socket doesn't leave by the rule's interface.
	LeakRouteMissing = "route-missing"
	// LeakNoIPRule: the address is in the geoip ranges of a group whose
	// names are routed, and no IP rule covers it — the app didn't ask
	// em-wall's DNS (hard-coded IPs, its own DNS-over-HTTPS, a cached
	// answer). Suggest is the range to add as an IP rule.
	LeakNoIPRule = "no-ip-rule"
)

type LeakDTO struct {
	App         string `json:"app"`
	IP          string `json:"ip"`
	Iface       string `json:"iface"` // interface the socket leaves by
	Org         string `json:"org"`
	Country     string `json:"country"`
	Kind        string `json:"kind"`
	GroupKey    string `json:"groupKey"`
	GroupName   string `json:"groupName"`
	RuleID      int64  `json:"ruleId"`
	RulePattern string `json:"rulePattern"`
	RuleIface   string `json:"ruleIface"` // the rule's interface, as stored
	Suggest     string `json:"suggest"`   // range to route (an IP rule pattern)
	Conns       int    `json:"conns"`     // open right now; 0 = seen recently
	// Where the address is, for the map ("" precision = unknown), and the
	// traffic at the last scan in bytes/s.
	CountryName string  `json:"countryName"`
	City        string  `json:"city"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	Precision   string  `json:"precision"`
	RateUp      float64 `json:"rateUp"`
	RateDown    float64 `json:"rateDown"`
	FirstSeen   string  `json:"firstSeen"`
	LastSeen    string  `json:"lastSeen"`
}

type LeaksResult struct {
	// Active is false while route rules are off (power blocks-only/off):
	// nothing is meant to be routed, so nothing can leak.
	Active    bool      `json:"active"`
	Leaks     []LeakDTO `json:"leaks"`
	ScannedAt string    `json:"scannedAt"`
}

// MethodChallengesList lists the sites recently found behind a bot check
// (Cloudflare's challenge, AWS WAF). The provider ties a solved check to the
// client's IP, so em-wall sends the check out the way the site went,
// whatever rule the check's own hosts match (daemon/challengewatch.go). What
// it can't do is get past a rule that blocks those hosts: such a site lists
// the rules in BlockedBy. Params: none. Result: ChallengesResult.
const MethodChallengesList = "challenges.list"

// ChallengeSiteDTO is one site that answered with a bot check.
type ChallengeSiteDTO struct {
	Host         string `json:"host"`
	Provider     string `json:"provider"` // challenge.Cloudflare | challenge.AWSWAF
	ProviderName string `json:"providerName"`
	// Exit is what the site last left by, and so what its check leaves by:
	// an upstream's name, an interface, or "direct".
	Exit   string `json:"exit"`
	SeenAt string `json:"seenAt"` // last visit, RFC3339
	// BlockedBy are the rules that block the check, if any. The site can't
	// open while there is one.
	BlockedBy []ChallengeBlockDTO `json:"blockedBy"`
}

// ChallengeBlockDTO is a block rule matching one of a check's hosts.
type ChallengeBlockDTO struct {
	Host        string `json:"host"`
	RuleID      int64  `json:"ruleId"`
	RulePattern string `json:"rulePattern"`
}

type ChallengesResult struct {
	// Active is false while route rules are off: every name leaves direct,
	// so there is nothing to keep together.
	Active bool               `json:"active"`
	Sites  []ChallengeSiteDTO `json:"sites"`
}

// MethodCallsStatus reports the call switches: whether each service's call
// media leaves direct right now, and the measurements behind it
// (daemon/calls.go). The switches themselves are the settings
// SettingCallsMeet and SettingCallsTeams. Params: CallsStatusParams. Result:
// CallsResult.
const MethodCallsStatus = "calls.status"

// Call switch settings: "true" lets the service's call media leave direct
// when that is faster. Off by default, since the service then sees the
// user's real address.
const (
	SettingCallsMeet  = "calls_direct_meet"
	SettingCallsTeams = "calls_direct_teams"
)

type CallsStatusParams struct {
	// Check starts measuring again; poll until Checking is false.
	Check bool `json:"check"`
}

// Why a service's call media goes the way it does (CallServiceDTO.Reason).
const (
	CallReasonOff         = "off"          // the switch is off
	CallReasonPaused      = "paused"       // route rules are off; everything is direct
	CallReasonUnrouted    = "unrouted"     // no rule sends it anywhere; already direct
	CallReasonChecking    = "checking"     // not measured yet; follows the rules
	CallReasonFaster      = "faster"       // direct: clearly faster
	CallReasonProxyNoUDP  = "proxy-no-udp" // direct: the proxy carries no UDP
	CallReasonSlower      = "slower"       // follows the rules: direct isn't faster
	CallReasonBlocked     = "blocked"      // follows the rules: direct UDP gets no answer
	CallReasonRouteFailed = "route-failed" // follows the rules: the direct route wouldn't install
	CallReasonNoNetwork   = "no-network"   // follows the rules: no default route right now
)

type CallServiceDTO struct {
	Service string `json:"service"` // "meet" | "teams"
	Name    string `json:"name"`
	Setting string `json:"setting"` // SettingCallsMeet | SettingCallsTeams
	Enabled bool   `json:"enabled"`
	// Direct: em-wall sends this service's call media out on the machine's
	// own connection right now.
	Direct bool   `json:"direct"`
	Reason string `json:"reason"`
	// Pending: a change is due but waits for the current call to end.
	Pending bool `json:"pending"`
	// DirectMs and ProxyMs are median round trips to the service's relay;
	// -1 = no answer or not measured.
	DirectMs  int    `json:"directMs"`
	ProxyMs   int    `json:"proxyMs"`
	Via       string `json:"via"`       // the upstream ProxyMs was measured through
	CheckedAt string `json:"checkedAt"` // RFC3339; "" = never
}

type CallsResult struct {
	Services []CallServiceDTO `json:"services"`
	Checking bool             `json:"checking"` // measuring now
}

// MethodPowerSet is the power switch, without uninstalling: "on",
// "blocks-only" (block rules apply, route rules don't — proxies bypassed)
// or "off" (no rules, system DNS put back, encrypted-DNS block lifted).
// Leaving "on" removes every route em-wall installed and closes open
// proxied connections. Persisted across daemon restarts.
// Params: PowerSetParams; result: PowerResult.
const MethodPowerSet = "power.set"

// Power modes.
const (
	PowerOn         = "on"
	PowerBlocksOnly = "blocks-only"
	PowerOff        = "off"
)

type PowerSetParams struct {
	Mode string `json:"mode"`
}

type PowerResult struct {
	Mode string `json:"mode"`
}

type RuleDTO struct {
	ID        int64  `json:"id"`
	Pattern   string `json:"pattern"`
	Action    string `json:"action"` // "block" or "allow"
	Interface string `json:"interface"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type RulesAddParams struct {
	Pattern   string `json:"pattern"`
	Action    string `json:"action"`
	Interface string `json:"interface"`
	Enabled   bool   `json:"enabled"`
	// AckExits confirms routing through a subscription whose nodes leave
	// from more than one exit IP (docs/xray-sub-exit.md). Without it such
	// a write fails with an error starting "multi-exit:".
	AckExits bool `json:"ackExits,omitempty"`
}

type RulesUpdateParams struct {
	ID        int64  `json:"id"`
	Pattern   string `json:"pattern"`
	Action    string `json:"action"`
	Interface string `json:"interface"`
	Enabled   bool   `json:"enabled"`
	// AckExits confirms routing through a subscription whose nodes leave
	// from more than one exit IP (docs/xray-sub-exit.md). Without it such
	// a write fails with an error starting "multi-exit:".
	AckExits bool `json:"ackExits,omitempty"`
}

type RulesDeleteParams struct {
	ID int64 `json:"id"`
}

// RulesBulkUpdateParams retargets every rule in IDs to the same
// (Action, Interface) pair. Pattern and Enabled are intentionally not
// exposed — the bulk toolbar is for changing where rules route to, not
// for renaming or toggling them.
type RulesBulkUpdateParams struct {
	IDs       []int64 `json:"ids"`
	Action    string  `json:"action"`    // "block" or "route"
	Interface string  `json:"interface"` // empty for block, required for route
	// AckExits confirms routing through a subscription whose nodes leave
	// from more than one exit IP (docs/xray-sub-exit.md). Without it such
	// a write fails with an error starting "multi-exit:".
	AckExits bool `json:"ackExits,omitempty"`
}

// RulesBulkSetEnabledParams enables or disables every rule in IDs.
// IDs that no longer exist are skipped.
type RulesBulkSetEnabledParams struct {
	IDs     []int64 `json:"ids"`
	Enabled bool    `json:"enabled"`
}

// RulesBulkDeleteParams deletes every rule in IDs. IDs that no longer
// exist are skipped.
type RulesBulkDeleteParams struct {
	IDs []int64 `json:"ids"`
}

// RuleRestoreItem is one deleted rule to re-create: the fields of the
// RuleDTO the UI kept before deleting it. The ID is not reused.
type RuleRestoreItem struct {
	Pattern   string `json:"pattern"`
	Action    string `json:"action"`
	Interface string `json:"interface"`
	Enabled   bool   `json:"enabled"`
}

// RulesBulkRestoreParams re-creates rules the UI just deleted (Undo).
// Each rule is validated like rules.add; one that can't be restored is
// reported in the result, not fatal to the batch. The one batch-wide
// refusal is a multi-exit subscription whose exits changed past what the
// user accepted (error starting "multi-exit:", nothing written): AckSubs
// names the subscriptions the user has since confirmed.
type RulesBulkRestoreParams struct {
	Rules   []RuleRestoreItem `json:"rules"`
	AckSubs []string          `json:"ackSubs,omitempty"`
}

// RuleRestoreSkip is a rule bulk-restore did not re-create.
type RuleRestoreSkip struct {
	Pattern string `json:"pattern"`
	Reason  string `json:"reason"` // "exists" when the pattern is back already
}

type RulesBulkRestoreResult struct {
	Restored []RuleDTO         `json:"restored"`
	Skipped  []RuleRestoreSkip `json:"skipped"`
}

type SettingsGetParams struct {
	Key     string `json:"key"`
	Default string `json:"default"`
}

type SettingsSetParams struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type LogsRecentParams struct {
	Limit  int    `json:"limit"`
	Filter string `json:"filter"` // "", "route", "block", "unavailable", or exact action
}

// Text-log sources for logs.tail.
const (
	LogSourceDaemon     = "daemon"
	LogSourceXrayError  = "xray-error"
	LogSourceXrayAccess = "xray-access"
)

type LogsTailParams struct {
	Source string `json:"source"` // LogSource*; "" = daemon
	Lines  int    `json:"lines"`  // max lines returned; 0 = default, capped daemon-side
	Grep   string `json:"grep"`   // case-insensitive substring filter; "" = none
}

// LogsTailDTO is the end of one text log. Missing means the file doesn't
// exist or the source isn't configured; Truncated means only the file's
// tail was read, so older lines exist that weren't returned or searched.
type LogsTailDTO struct {
	Source    string   `json:"source"`
	Path      string   `json:"path"`
	Size      int64    `json:"size"`
	Missing   bool     `json:"missing"`
	Truncated bool     `json:"truncated"`
	Lines     []string `json:"lines"`
}

type LogDTO struct {
	ID        int64  `json:"id"`
	Timestamp string `json:"timestamp"`
	QueryName string `json:"queryName"`
	Action    string `json:"action"`
	RuleID    int64  `json:"ruleId"`
	Interface string `json:"interface"`
	ClientIP  string `json:"clientIp"`
}

type ActiveRouteDTO struct {
	Host      string `json:"host"`
	Interface string `json:"interface"`
	ExpiresAt string `json:"expiresAt"`
	RuleID    int64  `json:"ruleId"`
}

type InterfaceDTO struct {
	Name  string `json:"name"`
	Index int    `json:"index"`
	MTU   int    `json:"mtu"`
	Flags string `json:"flags"`
	Owner string `json:"owner"` // best-effort VPN/app label
}

type SystemRouteDTO struct {
	Family      string `json:"family"`
	Destination string `json:"destination"`
	Gateway     string `json:"gateway"`
	Flags       string `json:"flags"`
	Interface   string `json:"interface"`
}

type GroupDTO struct {
	Key         string   `json:"key"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description"`
	Patterns    []string `json:"patterns"`
	Color       string   `json:"color"`     // brand accent hex, "" if none
	Category    string   `json:"category"`  // display section, e.g. "AI"/"Developer"; "Custom" for user groups
	Custom      bool     `json:"custom"`    // true = user-created (editable/deletable)
	RuleCount   int      `json:"ruleCount"` // how many stored rules match this group's patterns
	// MissingPatterns are this group's patterns that no stored rule covers.
	// Non-empty only when RuleCount > 0 — i.e. the group was applied and then
	// drifted, typically because an app update added domains to the curated
	// list. This is what the UI's "+N new" / Sync affordance keys off.
	MissingPatterns []string `json:"missingPatterns"`
	// SourceTag is the geosite tag a custom group was created from; "" for
	// every other group. TagNew are the tag's patterns the definition lacks
	// (a newer geosite.dat added them; groups.sync-tag adds them). TagGone
	// are definition patterns the tag no longer lists — reported, never
	// removed automatically.
	SourceTag string   `json:"sourceTag,omitempty"`
	TagNew    []string `json:"tagNew,omitempty"`
	TagGone   []string `json:"tagGone,omitempty"`
	// IgnoredPatterns are new patterns the user chose not to sync
	// (groups.sync-ignore). They are already left out of MissingPatterns
	// and TagNew, and groups.sync / groups.sync-tag skip them.
	IgnoredPatterns []string `json:"ignoredPatterns,omitempty"`
	// UsedBy lists hostnames em-wall itself resolves that the group's
	// patterns cover (routing the group also routes those lookups).
	UsedBy []SelfUseDTO `json:"usedBy,omitempty"`
}

// DynamicGroupDTO reports one dynamic group's refresh outcome: how many
// prefixes its vendor feed now yields, and how many stored rules that
// changed. Error is set when the fetch/parse failed — the group then keeps
// whatever pattern list it had.
type DynamicGroupDTO struct {
	Key       string `json:"key"`
	Patterns  int    `json:"patterns"`
	Added     int    `json:"added"`
	Removed   int    `json:"removed"`
	FetchedAt string `json:"fetchedAt"`
	Error     string `json:"error,omitempty"`
}

// GroupsAddParams creates a custom group. Key is optional — the daemon
// derives a "custom:"-prefixed slug from DisplayName when empty.
type GroupsAddParams struct {
	Key         string   `json:"key"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description"`
	Patterns    []string `json:"patterns"`
	Color       string   `json:"color"`
	SourceTag   string   `json:"sourceTag,omitempty"` // geosite tag, set by suggest.accept
}

// GroupsUpdateParams edits an existing custom group, matched by Key.
type GroupsUpdateParams struct {
	Key         string   `json:"key"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description"`
	Patterns    []string `json:"patterns"`
	Color       string   `json:"color"`
}

// GroupsDeleteParams removes a custom group definition. When DeleteRules is
// true, rules created from the group's patterns are purged too.
type GroupsDeleteParams struct {
	Key         string `json:"key"`
	DeleteRules bool   `json:"deleteRules"`
}

type GroupsIconParams struct {
	Key string `json:"key"`
}

type GroupIconDTO struct {
	Key     string `json:"key"`
	MIME    string `json:"mime"`
	DataB64 string `json:"data"`
}

type GroupsApplyParams struct {
	Key       string `json:"key"`       // group key (e.g. "anthropic")
	Action    string `json:"action"`    // "block" or "route"
	Interface string `json:"interface"` // empty for block, required for route
	Enabled   bool   `json:"enabled"`
	// AckExits confirms routing through a subscription whose nodes leave
	// from more than one exit IP (docs/xray-sub-exit.md). Without it such
	// a write fails with an error starting "multi-exit:".
	AckExits bool `json:"ackExits,omitempty"`
}

// GroupsSyncParams tops up a group that is already applied: only the
// patterns no stored rule covers get inserted. Action/Interface are
// optional — when empty the daemon copies the shape (action, interface,
// enabled) of the group's existing rules, so the user doesn't have to
// re-pick the proxy they chose when they first applied the group.
type GroupsSyncParams struct {
	Key string `json:"key"`
	// Patterns, when set, limits the sync to these missing patterns; the
	// rest stay on offer. Empty = every missing, non-ignored pattern.
	Patterns  []string `json:"patterns,omitempty"`
	Action    string   `json:"action"`    // optional override
	Interface string   `json:"interface"` // optional override
	// AckExits confirms routing through a subscription whose nodes leave
	// from more than one exit IP (docs/xray-sub-exit.md). Without it such
	// a write fails with an error starting "multi-exit:".
	AckExits bool `json:"ackExits,omitempty"`
}

type GroupsApplyResult struct {
	Created []RuleDTO `json:"created"` // rules that were inserted
	Skipped []string  `json:"skipped"` // patterns skipped because they already exist
}

// GroupsDeleteRulesParams identifies which group's rules to remove.
// The daemon resolves the group key to its pattern list and deletes
// every rule whose pattern matches one of those patterns exactly.
type GroupsDeleteRulesParams struct {
	Key string `json:"key"`
}

// GroupsSetEnabledParams flips the enabled flag on every rule that
// was created from a group's patterns. Same matching rule as delete.
type GroupsSetEnabledParams struct {
	Key     string `json:"key"`
	Enabled bool   `json:"enabled"`
}

// GroupsBulkResult reports how many rules were touched by a bulk
// operation. RuleIDs is the list affected, in case the UI wants to
// invalidate cached state for them.
type GroupsBulkResult struct {
	Affected int     `json:"affected"`
	RuleIDs  []int64 `json:"ruleIds"`
}

// ProxyDTO is the public view of a stored upstream proxy. Note: the
// Password field is intentionally omitted — list/get/update responses
// never carry it. The UI displays HasPassword instead so the user
// knows credentials are stored without exposing them, and editing
// a proxy without setting Password keeps the previous value.
type ProxyDTO struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Protocol    string `json:"protocol"` // "socks5" or "http"
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	HasPassword bool   `json:"hasPassword"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type ProxiesAddParams struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type ProxiesUpdateParams struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	// Password: empty string means "keep existing", any non-empty value
	// replaces the stored password. The UI shows a "leave blank to
	// keep" hint when editing.
	Password string `json:"password"`
}

type ProxiesDeleteParams struct {
	ID int64 `json:"id"`
}

// ProxiesTestParams identifies the proxy to dial. Phase A returns a
// placeholder result; Phase B wires this to an actual connect-and-
// handshake test via core/proxy.Dialer.
type ProxiesTestParams struct {
	ID int64 `json:"id"`
}

type ProxiesTestResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// XrayDTO is the public view of one stored xray outbound entry.
// Outbound carries the raw JSON the user wrote; the UI's editor reads
// and writes it as a string for round-tripping comments + formatting.
// SocksPort is read-only — it's assigned by the daemon at Add time
// and never changes for the lifetime of the entry.
type XrayDTO struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Outbound  string `json:"outbound"`
	SocksPort int    `json:"socksPort"`
	Enabled   bool   `json:"enabled"`
	// Dialer, when non-empty, marks this entry a "master": its sockopt is
	// tunneled through a leastPing balancer over the referenced nodes.
	// Comma-separated typed refs: xray:NAME / xraysub:NAME / proxy:NAME.
	Dialer string `json:"dialer"`
	// Mux opts the entry into connection multiplexing. MuxNote says why it
	// won't take effect for this outbound (empty = it will).
	Mux     bool   `json:"mux"`
	MuxNote string `json:"muxNote"`
	// Fragment splits the TLS ClientHello (or first packets) of the
	// entry's own dial — for a master, of its pool nodes' dials. Nil =
	// off. FragmentNote says why it won't take effect (empty = it will).
	Fragment     *XrayFragment `json:"fragment"`
	FragmentNote string        `json:"fragmentNote"`
	// Origin, when this entry was promoted out of a subscription's node
	// pool. SubName is the subscription it came from, empty for a
	// hand-written entry. SourceGone marks a promoted entry whose node is
	// no longer in that pool — dropped by the provider, or rotated so its
	// fingerprint changed. The entry still works if the server it points
	// at is still up; the flag says nobody is refreshing it any more.
	SubName    string `json:"subName"`
	SourceGone bool   `json:"sourceGone"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

// XrayFragment mirrors xray.Fragment: Packets "tlshello" or "1-3",
// Length and Interval as "MIN-MAX" (bytes / milliseconds). Empty fields
// take the defaults.
type XrayFragment struct {
	Packets  string `json:"packets"`
	Length   string `json:"length"`
	Interval string `json:"interval"`
}

type XrayAddParams struct {
	Name     string        `json:"name"`
	Outbound string        `json:"outbound"`
	Enabled  bool          `json:"enabled"`
	Dialer   string        `json:"dialer"`
	Mux      bool          `json:"mux"`
	Fragment *XrayFragment `json:"fragment"`
}

type XrayUpdateParams struct {
	ID       int64         `json:"id"`
	Name     string        `json:"name"`
	Outbound string        `json:"outbound"`
	Enabled  bool          `json:"enabled"`
	Dialer   string        `json:"dialer"`
	Mux      bool          `json:"mux"`
	Fragment *XrayFragment `json:"fragment"`
}

// XrayBulkDialerParams edits the Dialer of every entry in IDs in one
// atomic write and one xray reconcile. Mode is "replace" (Dialer becomes
// exactly the given refs; empty clears it), "add" (append refs an entry
// doesn't already name) or "remove" (drop the given refs). The whole batch
// is rejected if any ref is unknown or any resulting dialer graph cycles.
type XrayBulkDialerParams struct {
	IDs    []int64 `json:"ids"`
	Mode   string  `json:"mode"`
	Dialer string  `json:"dialer"`
}

// XrayBulkDialerResult counts entries whose Dialer actually changed.
type XrayBulkDialerResult struct {
	Updated int `json:"updated"`
}

// XraySetDTO is the public view of one outbound set. Members are typed
// refs ("xray:NAME" / "proxy:NAME") in fallback order — the daemon uses
// the first one that dials, exactly as an inline "xray:a,b,c" binding
// does. The counts are computed daemon-side so the UI can badge a set
// without a second round-trip.
type XraySetDTO struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Members []string `json:"members"`
	Enabled bool     `json:"enabled"`
	// MissingMembers lists refs whose target no longer exists. Non-empty
	// means the set is partly broken; the UI flags it.
	MissingMembers []string `json:"missingMembers"`
	// UsableCount is how many members are present AND currently enabled,
	// i.e. how many the daemon could actually fall back through. Zero
	// means every rule bound to this set is failing.
	UsableCount int `json:"usableCount"`
	// RuleCount is how many rules bind to this set. Guards deletion and
	// tells the user the blast radius of an edit.
	RuleCount int `json:"ruleCount"`
	// Interface is the literal binding this set currently expands to,
	// shown read-only in the UI so the indirection stays inspectable.
	Interface string `json:"interface"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type XraySetAddParams struct {
	Name    string   `json:"name"`
	Members []string `json:"members"`
	Enabled bool     `json:"enabled"`
}

type XraySetUpdateParams struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Members []string `json:"members"`
	Enabled bool     `json:"enabled"`
}

// XraySubDTO is the public view of a subscription plus its node counts.
type XraySubDTO struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	UserAgent   string `json:"userAgent"`
	IntervalSec int    `json:"intervalSec"`
	NodeCap     int    `json:"nodeCap"`
	Enabled     bool   `json:"enabled"`
	LastFetched string `json:"lastFetched"` // RFC3339, empty if never
	LastError   string `json:"lastError"`
	NodeCount   int    `json:"nodeCount"`
	ActiveCount int    `json:"activeCount"`
	// Strategy is how pools drawing on this subscription switch between
	// its nodes: "auto" (default), "stable", "agile" or "manual".
	Strategy    string `json:"strategy"`
	PinnedCount int    `json:"pinnedCount"`
	// RuleCount is how many rules route through this subscription as an
	// exit ("xraysub:NAME").
	RuleCount int `json:"ruleCount"`
	// Data-quota accounting from the provider's Subscription-Userinfo
	// header, byte counters. Expire is a Unix timestamp (0 = never). All
	// zero means the provider never reported quota — frontend hides the bar.
	UsageUpload   int64  `json:"usageUpload"`
	UsageDownload int64  `json:"usageDownload"`
	UsageTotal    int64  `json:"usageTotal"`
	UsageExpire   int64  `json:"usageExpire"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// XraySubExitDTO is one subscription's exit-IP verdict
// (docs/xray-sub-exit.md).
type XraySubExitDTO struct {
	SubID   int64  `json:"subId"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// Verdict: "single" (every measured node leaves from one IP), "multi"
	// (two or more IPs, a rotating node included) or "unverified" (no node
	// measured yet).
	Verdict string             `json:"verdict"`
	Exits   []XraySubExitIPDTO `json:"exits"`
	// RotatingNodes names nodes seen with more than one exit IP within the
	// memory window.
	RotatingNodes []string `json:"rotatingNodes"`
	Measured      int      `json:"measured"`
	Unmeasured    int      `json:"unmeasured"`
	// Accepted is the exit set the user confirmed; NeedsAck is true while
	// the verdict is multi and an exit outside Accepted exists.
	Accepted   []string `json:"accepted"`
	NeedsAck   bool     `json:"needsAck"`
	RuleCount  int      `json:"ruleCount"`
	LastCheck  string   `json:"lastCheck"` // RFC3339, empty if never
	Checking   bool     `json:"checking"`
	Strategy   string   `json:"strategy"`
	PinnedOnly bool     `json:"pinnedOnly"` // manual strategy: only pinned nodes count
}

type XraySubExitIPDTO struct {
	IP      string `json:"ip"`
	Country string `json:"country"`
	Nodes   int    `json:"nodes"`
}

type XraySubExitIDParams struct {
	ID int64 `json:"id"` // 0 = every subscription (checkExits only)
}

type XraySubAddParams struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	UserAgent   string `json:"userAgent"`
	IntervalSec int    `json:"intervalSec"`
	NodeCap     int    `json:"nodeCap"`
	Enabled     bool   `json:"enabled"`
}

type XraySubUpdateParams struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	UserAgent   string `json:"userAgent"`
	IntervalSec int    `json:"intervalSec"`
	NodeCap     int    `json:"nodeCap"`
	Enabled     bool   `json:"enabled"`
}

type XraySubDeleteParams struct {
	ID int64 `json:"id"`
}

type XraySubSetEnabledParams struct {
	ID      int64 `json:"id"`
	Enabled bool  `json:"enabled"`
}

// XraySubRefreshParams triggers an immediate fetch. ID 0 refreshes every
// subscription that is due.
type XraySubRefreshParams struct {
	ID int64 `json:"id"`
}

type XraySubRefreshResult struct {
	OK      bool   `json:"ok"`
	Nodes   int    `json:"nodes"`
	Message string `json:"message"`
}

type XraySubNodesParams struct {
	SubID int64 `json:"subId"`
}

// XraySubNodeDTO is one node in a subscription's pool. Disabled is the
// durable manual toggle; Active reflects enabled∧¬disabled∧within-cap.
type XraySubNodeDTO struct {
	Fingerprint string `json:"fingerprint"`
	Name        string `json:"name"`
	Active      bool   `json:"active"`
	Disabled    bool   `json:"disabled"`
	Pinned      bool   `json:"pinned"`    // a manual pool routes only through pinned nodes
	LatencyMs   int    `json:"latencyMs"` // -1 = unknown
	// ImportedAs names the standalone xray entry already promoted out of
	// this node, empty if there is none. Drives the node row's Add /
	// Added state.
	ImportedAs string `json:"importedAs"`
}

type XraySubSetStrategyParams struct {
	ID       int64  `json:"id"`
	Strategy string `json:"strategy"`
}

// XraySubSetNodePinnedParams pins or unpins one node. An empty Fingerprint
// with Pinned false clears every pin of the subscription.
type XraySubSetNodePinnedParams struct {
	SubID       int64  `json:"subId"`
	Fingerprint string `json:"fingerprint"`
	Pinned      bool   `json:"pinned"`
}

type XraySubSetNodeDisabledParams struct {
	SubID       int64  `json:"subId"`
	Fingerprint string `json:"fingerprint"`
	Disabled    bool   `json:"disabled"`
}

// XraySubImportNodeParams promotes one node of a subscription's pool into
// a standalone xray entry, so a rule or an outbound set can target it by
// name. Name is optional — blank derives one from the node's display name
// via xray.SuggestName, deduped against existing entries.
type XraySubImportNodeParams struct {
	SubID       int64  `json:"subId"`
	Fingerprint string `json:"fingerprint"`
	Name        string `json:"name"`
}

// XrayObservatoryResult carries the current balancer winners (fingerprints
// of the nodes each master dialer is spreading connections over — the
// daemon's shortlist when it has one, see daemon/xray_shortlist.go), parsed
// daemon-side from `xray api bi` text. Raw is kept for debugging. Empty when no
// dialer slots are running.
type XrayObservatoryResult struct {
	Winners []string `json:"winners"`
	Raw     string   `json:"raw"`
	// Nodes is the burst observatory's live view of every pool member,
	// keyed like Winners (node fingerprint, or "xray-"/"proxy-" key).
	// A member absent from the map isn't in any pool right now (idle,
	// disabled, over the cap) and so isn't being pinged.
	Nodes map[string]XrayNodePing `json:"nodes"`
}

// XrayNodePing is one pool member's health-ping result.
type XrayNodePing struct {
	// LatencyMs is the last successful ping's RTT, -1 when there is none
	// yet (just loaded) or every recent ping failed.
	LatencyMs int `json:"latencyMs"`
	// Down: every recent ping failed.
	Down bool `json:"down"`
	// Parked: left out of its pool for staying down (daemon/xray_nodepark.go);
	// not pinged until its trial.
	Parked bool `json:"parked"`
}

type XrayDeleteParams struct {
	ID int64 `json:"id"`
}

type XraySetEnabledParams struct {
	ID      int64 `json:"id"`
	Enabled bool  `json:"enabled"`
}

// XrayStatus is the snapshot the Xray panel polls — surfaces both
// the binary's version (empty if disabled or probe failed) and
// whether the supervisor considers itself enabled (binary on disk).
// PortRangeStart/End are exposed so the UI can warn before the
// allocator fills up.
type XrayStatus struct {
	Enabled        bool     `json:"enabled"`
	Running        bool     `json:"running"`
	Version        string   `json:"version"`
	PortRangeStart int      `json:"portRangeStart"`
	PortRangeEnd   int      `json:"portRangeEnd"`
	LastExit       string   `json:"lastExit"`
	RecentLogs     []string `json:"recentLogs"`
}

// XrayRoutingResult is the round-trip envelope for the global routing
// rules editor — a single string holding a JSON array of rule objects.
// Empty means "no user rules; only the per-entry inbound→outbound
// pairs are emitted".
type XrayRoutingResult struct {
	Rules string `json:"rules"`
}

type XraySetRoutingParams struct {
	Rules string `json:"rules"`
}

// XrayParseLinkParams carries the raw share URI the UI wants converted.
// Supported schemes: vless://, vmess://, trojan://, ss://.
type XrayParseLinkParams struct {
	Link string `json:"link"`
}

// XrayParseLinkResult is what the link parser returns: a suggested
// entry name (derived from the URI fragment, normalized) and the
// outbound JSON block ready to drop into a new entry.
type XrayParseLinkResult struct {
	Name     string `json:"name"`
	Outbound string `json:"outbound"`
}

// XrayShareLinkParams names the entry to export as a share URI.
type XrayShareLinkParams struct {
	ID int64 `json:"id"`
}

// XrayShareLinkResult is the entry as a share URI (the inverse of
// parseLink). Master is set when the entry has a Dialer: the link holds
// only the master's own server, so whoever imports it connects to that
// server directly — the dialer chain through the pool is not in it.
// Omitted lists everything else the link could not carry (mux,
// fragment, extra servers, sockopt, …); empty means nothing was lost.
type XrayShareLinkResult struct {
	Link    string   `json:"link"`
	Master  bool     `json:"master"`
	Dialer  string   `json:"dialer"`
	Omitted []string `json:"omitted"`
}

// XrayTestParams asks the daemon to dial Target through entry ID's
// local SOCKS5 inbound and time the connect+handshake. Target is
// "host:port" (the default in the UI is 1.1.1.1:443). Empty Target
// makes the daemon use 1.1.1.1:443.
type XrayTestParams struct {
	ID     int64  `json:"id"`
	Target string `json:"target"`
}

// XrayTestResult mirrors ProxiesTestResult. OK=true means the
// connect+handshake completed; Message is human-readable (success
// path includes the round-trip duration). ExitIP/Country/Region/City
// come solely from an ip-api.com probe dialed through the entry's own
// SOCKS5 inbound, so they describe the real exit. There is no fallback:
// if the probe fails they are all empty, never the configured server
// address (that is just the first hop, and may resolve to a FakeIP).
type XrayTestResult struct {
	OK        bool   `json:"ok"`
	Message   string `json:"message"`
	LatencyMS int    `json:"latencyMs"`
	ExitIP    string `json:"exitIp"`  // actual public exit IP
	Country   string `json:"country"` // ISO 3166-1 alpha-2 code, e.g. "DE"
	Region    string `json:"region"`  // state / province, e.g. "Bavaria"
	City      string `json:"city"`    // city, e.g. "Munich"
}

// ExitIPResult is the public egress identity for one path — the system
// default route (net.public-ip) or a single rule's interface
// (rules.exit-ip). ExitIP/geo come from an ip-api.com probe dialed
// through that path, so they reflect what destination sites actually
// see. Probed=false with a populated Message explains why no IP could
// be determined (block rule, app/proxy not running, probe timeout).
type ExitIPResult struct {
	Interface string `json:"interface"` // "" = system default route; else the rule's interface
	ExitIP    string `json:"exitIp"`    // public egress IP, "" if unknown
	Country   string `json:"country"`   // ISO 3166-1 alpha-2, e.g. "DE"
	Region    string `json:"region"`    // state / province
	City      string `json:"city"`      // city
	Probed    bool   `json:"probed"`    // true if a live exit IP was obtained
	Message   string `json:"message"`   // human-readable note (errors / why no IP)
}

// RuleExitIPParams identifies the rule whose egress to probe. The
// daemon resolves the rule's Interface to a dialer and probes through
// it (block rules short-circuit; allow rules use the default route).
type RuleExitIPParams struct {
	RuleID int64 `json:"ruleId"`
}

// UsageQueryParams selects a window and grouping for proxied-traffic byte
// stats. FromUnix/ToUnix are unix seconds (inclusive). Dimension is one of
// "group", "domain", "proxy"; empty defaults to "domain".
type UsageQueryParams struct {
	FromUnix   int64  `json:"fromUnix"`
	ToUnix     int64  `json:"toUnix"`
	Dimension  string `json:"dimension"`
	BucketSecs int64  `json:"bucketSecs"` // display bucket width; <60 clamps to stored 60s granularity
}

// UsagePointDTO is one aggregated bucket for the dashboard: BucketUnix is
// the 5-minute bucket start (unix seconds), Key is the dimension value
// (group key, domain, or proxy name), and the byte totals are the summed
// sent/received for that bucket+key.
type UsagePointDTO struct {
	BucketUnix int64  `json:"bucketUnix"`
	Key        string `json:"key"`
	BytesSent  int64  `json:"bytesSent"`
	BytesRecv  int64  `json:"bytesRecv"`
}

// ExportSelection picks what goes into an export bundle. When All is true
// the other fields are ignored and everything (all rules + all custom
// groups) is exported. Otherwise the bundle is the union of: the rules in
// RuleIDs, the rules matching each curated group in CuratedKeys, and each
// custom group in CustomKeys (definition + its matching rules).
type ExportSelection struct {
	All         bool     `json:"all"`
	RuleIDs     []int64  `json:"ruleIds"`
	CuratedKeys []string `json:"curatedKeys"`
	CustomKeys  []string `json:"customKeys"`
}

// ExportParams asks the daemon to build and encrypt a bundle. Passphrase is
// mandatory — exports are always encrypted.
type ExportParams struct {
	Selection  ExportSelection `json:"selection"`
	Passphrase string          `json:"passphrase"`
}

// ExportResult carries the encrypted bundle as base64 (the app writes it to
// a file via a save dialog) plus a suggested filename and a content tally.
type ExportResult struct {
	Blob        string `json:"blob"`     // base64 of the encrypted envelope JSON
	Filename    string `json:"filename"` // suggested file name
	RuleCount   int    `json:"ruleCount"`
	GroupCount  int    `json:"groupCount"`
	SubCount    int    `json:"subCount"`
	MasterCount int    `json:"masterCount"`
}

// ImportParams carries a base64-encoded encrypted bundle and its passphrase.
type ImportParams struct {
	Blob       string `json:"blob"`
	Passphrase string `json:"passphrase"`
}

// ImportResult tallies what the import applied. Existing rules (matched by
// pattern) and existing custom groups (matched by key) are skipped, not
// overwritten.
type ImportResult struct {
	RulesCreated   int      `json:"rulesCreated"`
	RulesSkipped   int      `json:"rulesSkipped"`
	GroupsCreated  int      `json:"groupsCreated"`
	GroupsSkipped  int      `json:"groupsSkipped"`
	SubsCreated    int      `json:"subsCreated"`
	SubsSkipped    int      `json:"subsSkipped"`
	MastersCreated int      `json:"mastersCreated"`
	MastersSkipped int      `json:"mastersSkipped"`
	Warnings       []string `json:"warnings"`
}

type SystemDNSStatus struct {
	Active            bool                `json:"active"`            // any service has 127.0.0.1
	Upstream          []string            `json:"upstream"`          // current daemon upstream
	DetectedResolvers []string            `json:"detectedResolvers"` // what scutil sees (incl. loopback)
	PerService        map[string][]string `json:"perService"`        // current per-service DNS
}

// ---- Geo data ----

// GeoFileDTO is one geo data file's state.
type GeoFileDTO struct {
	File      string `json:"file"`   // "geosite" | "geoip" | "city" | "asn"
	Source    string `json:"source"` // source key, e.g. "loyalsoldier", "dbip"
	Present   bool   `json:"present"`
	Version   string `json:"version"`   // release tag / month, "" if unknown
	UpdatedAt string `json:"updatedAt"` // RFC 3339, "" if never
	NextDue   string `json:"nextDue"`   // RFC 3339, "" if auto-update off
	SizeBytes int64  `json:"sizeBytes"`
	Entries   int    `json:"entries"`   // tags (dat) or networks (mmdb)
	HasBackup bool   `json:"hasBackup"` // .bak present → rollback possible
	LastError string `json:"lastError,omitempty"`
}

type GeoStatusResult struct {
	Files []GeoFileDTO `json:"files"`
	// Settings, mirrored for the Settings panel.
	GeositeSource string `json:"geositeSource"` // "loyalsoldier" | "chocolate4u" | "v2fly" | "custom"
	CustomURL     string `json:"customUrl"`     // geosite custom base URL when source = custom
	AutoUpdate    bool   `json:"autoUpdate"`
	FetchVia      string `json:"fetchVia"` // "" = direct only, else an Interface ("xrayset:nj") tried after direct fails
	Updating      bool   `json:"updating"`
}

type GeoUpdateParams struct {
	File string `json:"file,omitempty"` // "" = all
}

// ---- Group suggestions ----

// SuggestionDTO is one geosite tag seen in recent DNS traffic that no group
// fully covers.
type SuggestionDTO struct {
	Tag         string   `json:"tag"`         // "SPOTIFY"
	DisplayName string   `json:"displayName"` // "Spotify"
	Patterns    []string `json:"patterns"`    // full translated list (what accept creates)
	CIDRs       []string `json:"cidrs"`       // same-named geoip tag, may be empty
	Skipped     int      `json:"skipped"`     // keyword/regexp entries that can't be used
	SeenNames   []string `json:"seenNames"`   // hostnames actually queried, most recent first (capped)
	Hits        int      `json:"hits"`
	LastSeen    string   `json:"lastSeen"` // RFC 3339
	// Missing are Patterns no stored rule covers yet; a tag only partly
	// covered by existing groups is suggested as just this part.
	Missing []string `json:"missing"`
	// Collisions are existing groups whose rules already route part of
	// the tag. A group with no rules over the overlap isn't one.
	Collisions []SuggestCollisionDTO `json:"collisions"`
	// Builtin is a curated group to apply instead of creating a custom
	// one: its key matches the tag, or it covers most of SeenNames.
	// "" = none.
	Builtin     string `json:"builtin"`
	BuiltinName string `json:"builtinName"`
	// UsedBy lists hostnames em-wall itself resolves that the tag's
	// patterns cover: routing the group also routes those lookups.
	UsedBy []SelfUseDTO `json:"usedBy"`
}

// SelfUseDTO is one hostname em-wall resolves for its own work.
type SelfUseDTO struct {
	Host    string `json:"host"`    // "github.com"
	Purpose string `json:"purpose"` // "geo data updates"
}

// SuggestCollisionDTO: an existing group already covering some of the tag.
type SuggestCollisionDTO struct {
	GroupKey   string   `json:"groupKey"`
	GroupName  string   `json:"groupName"`
	Custom     bool     `json:"custom"`     // only custom groups can be split
	Patterns   []string `json:"patterns"`   // the overlap
	Interfaces []string `json:"interfaces"` // distinct Interface values of the overlap's rules ("" = block/allow)
	Actions    []string `json:"actions"`
}

type SuggestDismissParams struct {
	Tag     string `json:"tag"`
	Forever bool   `json:"forever"` // false = "not now" (cooldown)
}

type SuggestTagParams struct {
	Tag string `json:"tag"`
}

// SuggestAcceptParams creates a custom group from a suggestion. Patterns
// empty = the suggestion's Missing list. No rules are created; the UI
// applies the group afterwards as with any other.
type SuggestAcceptParams struct {
	Tag         string   `json:"tag"`
	DisplayName string   `json:"displayName,omitempty"`
	Patterns    []string `json:"patterns,omitempty"`
	IncludeIPs  bool     `json:"includeIps"`
}

// SuggestSplitParams moves Patterns out of the listed custom groups'
// definitions into a new custom group. Rule rows are untouched, so routing
// does not change. Before carries the old definitions for undo.
type SuggestSplitParams struct {
	Tag         string   `json:"tag"`
	DisplayName string   `json:"displayName"`
	Patterns    []string `json:"patterns"`
	FromGroups  []string `json:"fromGroups"`
}

type SuggestSplitResult struct {
	NewGroupKey string               `json:"newGroupKey"`
	Before      []GroupsUpdateParams `json:"before"` // replay via groups.update to undo
}

// ---- World map ----

// MapPathsParams filters map.paths; empty = everything.
type MapPathsParams struct {
	Group string `json:"group,omitempty"` // group key
	Iface string `json:"iface,omitempty"` // rule Interface, e.g. "xrayset:nj"
	// Direct adds the connections apps make directly while em-wall is on
	// (flows with Direct set). Leaks are left out: leaks.list has them.
	Direct bool `json:"direct,omitempty"`
}

// Hop roles, in path order.
const (
	MapHopYou    = "you"
	MapHopPool   = "pool"   // subscription pool node (master entries only)
	MapHopServer = "server" // the entry's / proxy's own server
	MapHopExit   = "exit"   // measured exit IP, when it differs from server
	MapHopDest   = "dest"
)

// Hop states (MapHopDTO.State).
const (
	MapHopOK    = "ok"
	MapHopFlaky = "flaky" // demoted: it keeps dropping connections
	MapHopDown  = "down"  // an outage right now
)

type MapHopDTO struct {
	Role        string  `json:"role"`
	Label       string  `json:"label"` // entry/node name, hostname
	Host        string  `json:"host,omitempty"`
	IP          string  `json:"ip,omitempty"`
	Country     string  `json:"country"`
	CountryName string  `json:"countryName"`
	City        string  `json:"city"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	Precision   string  `json:"precision"` // "city" | "country" | "" (unplaced)
	ASN         uint32  `json:"asn"`
	Org         string  `json:"org"`
	Anycast     bool    `json:"anycast"`
	// Uncertain: the hop is a best guess. For a pool node: xray's balancer
	// picks per connection, and no single node took ≥80% of the slot's
	// picks in the last 30 s (xray access log; byte counters when nothing
	// was logged). Alternatives lists the other nodes, by share.
	Uncertain    bool     `json:"uncertain"`
	Alternatives []string `json:"alternatives,omitempty"`
	// State and Ms are the last health check of a pool node or server
	// (MapHopOK, …; "" = not measured, 0 = no answer time known). Only
	// upstreams bound next to others are probed.
	State string `json:"state,omitempty"`
	Ms    int    `json:"ms,omitempty"`
}

// MapFlowDTO aggregates live proxied connections (TCP and UDP) sharing one
// path and one group.
type MapFlowDTO struct {
	Group      string      `json:"group"` // group key, "" = no group
	GroupName  string      `json:"groupName"`
	GroupColor string      `json:"groupColor"`
	Iface      string      `json:"iface"`    // rule Interface
	Upstream   string      `json:"upstream"` // member that carries it
	Hosts      []string    `json:"hosts"`    // destination hostnames (capped)
	Hops       []MapHopDTO `json:"hops"`
	Conns      int         `json:"conns"`
	RateUp     float64     `json:"rateUp"` // bytes/s, last few seconds
	RateDown   float64     `json:"rateDown"`
	BytesUp    int64       `json:"bytesUp"` // since the connections opened
	BytesDown  int64       `json:"bytesDown"`
	// Direct: a connection that doesn't go through em-wall, read from the
	// system connection table while em-wall is switched off. Group is the
	// group the sockets were credited to (by address, by the name em-wall
	// last answered for it, or by app name), else "app:NAME" with no icon.
	// Hosts are names where known, else "Org · address".
	Direct bool `json:"direct,omitempty"`
	// Apps lists, for a direct flow credited to a group, the apps whose
	// sockets it holds, busiest first.
	Apps []string `json:"apps,omitempty"`
	// Quic is how many of Conns are QUIC (UDP to port 443).
	Quic int `json:"quic,omitempty"`
	// Call is "meet" or "teams" when this is a call's media. Group then only
	// says which icon to show.
	Call string `json:"call,omitempty"`
}

type MapPathsResult struct {
	Flows    []MapFlowDTO `json:"flows"`
	CityData bool         `json:"cityData"` // false = country centroids only
	// Mode is "direct" while em-wall is switched off: Flows are the
	// machine's own connections, not proxied ones. "" = proxied.
	Mode string `json:"mode,omitempty"`
	// You is this Mac, placed by its public IP (as in every flow's Hops).
	You MapHopDTO `json:"you"`
	// Down lists the servers that carried traffic in the last 30 minutes
	// and don't answer right now.
	Down        []MapHopDTO `json:"down,omitempty"`
	GeneratedAt string      `json:"generatedAt"`
}

// MapHistoryParams: only samples and events after Since (unix seconds);
// 0 = everything held.
type MapHistoryParams struct {
	Since int64 `json:"since,omitempty"`
}

// MapHistoryPath is one path that carried traffic: a MapFlowDTO without its
// numbers, which are in the samples. ID stays the same across calls.
type MapHistoryPath struct {
	ID   int64      `json:"id"`
	Flow MapFlowDTO `json:"flow"`
}

// MapHistoryFlow is what path ID carried in one sample.
type MapHistoryFlow struct {
	ID    int64   `json:"id"`
	Up    float64 `json:"up"` // bytes/s
	Down  float64 `json:"down"`
	Conns int     `json:"conns"`
	Quic  int     `json:"quic,omitempty"` // of Conns
}

type MapHistorySample struct {
	At    int64            `json:"at"` // unix seconds
	Flows []MapHistoryFlow `json:"flows"`
	Down  []MapHopDTO      `json:"down,omitempty"` // servers out at the time
}

// Map event kinds.
const (
	MapEventDown    = "down"    // a server that carried traffic stopped answering
	MapEventFlaky   = "flaky"   // … or was demoted for dropping connections
	MapEventUp      = "up"      // it answers again
	MapEventNetwork = "network" // this Mac changed network, or woke up
	MapEventLeak    = "leak"    // an app started bypassing a route rule
	MapEventPower   = "power"   // em-wall was switched on, off or to blocks only
)

type MapEventDTO struct {
	At   int64  `json:"at"`
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"` // the server, app or power mode
}

type MapHistoryResult struct {
	Paths   []MapHistoryPath   `json:"paths"`
	Samples []MapHistorySample `json:"samples"` // oldest first
	Events  []MapEventDTO      `json:"events"`  // oldest first
}

// GroupsSyncIgnoreParams ignores Patterns of group Key for sync (their
// "+N new" offer goes away and Sync skips them), or with Restore puts them
// back on offer.
type GroupsSyncIgnoreParams struct {
	Key      string   `json:"key"`
	Patterns []string `json:"patterns"`
	Restore  bool     `json:"restore,omitempty"`
}

// GroupsSyncTagParams names the geosite-sourced custom group to top up.
type GroupsSyncTagParams struct {
	Key string `json:"key"`
	// Patterns, when set, adds only these of the tag's new patterns.
	Patterns []string `json:"patterns,omitempty"`
}
