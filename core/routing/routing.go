// Package routing installs and removes per-host routes that pin a
// destination IP to a specific egress interface. On macOS this calls
// `route -n add -host <ip> -interface <iface>` (and -inet6 for v6).
package routing

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Runner abstracts shelling out to /sbin/route. The default ExecRunner
// runs the real binary; tests inject a recorder.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

const (
	routeAddAttempts = 3
	routeAddBackoff  = 100 * time.Millisecond
)

type entry struct {
	host      string
	iface     string
	expiresAt time.Time
	ruleID    int64
	isNet     bool // route is a -net <cidr>, not a -host <ip>
	isV4      bool
	static    bool // never swept by TTL; lives until the rule is removed
}

// Manager owns the set of active host routes. Safe for concurrent use.
type Manager struct {
	runner Runner
	mu     sync.Mutex
	routes map[string]entry // key: host
	now    func() time.Time
}

func New(runner Runner) *Manager {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &Manager{
		runner: runner,
		routes: make(map[string]entry),
		now:    time.Now,
	}
}

// Install pins host to iface for ttl duration. Re-installing the same
// host with a different interface replaces the route.
func (m *Manager) Install(ctx context.Context, host, iface string, ttl time.Duration, ruleID int64) error {
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("routing: invalid IP %q", host)
	}
	if iface == "" {
		return fmt.Errorf("routing: empty interface")
	}

	m.mu.Lock()
	prev, had := m.routes[host]
	m.mu.Unlock()

	if had && prev.iface != iface {
		_ = m.removeOne(ctx, host, ip.To4() != nil, prev.isNet)
	}

	args := []string{"-n", "add"}
	if ip.To4() == nil {
		args = append(args, "-inet6")
	}
	args = append(args, "-host", host, "-interface", iface)

	// Retry on transient OS failures (EAGAIN, momentary resource limits):
	// a single `route add` hiccup must not fail-close the DNS answer and
	// drop the user's page load. "Already exists" is success, not an error.
	var out []byte
	var err error
	for attempt := 1; attempt <= routeAddAttempts; attempt++ {
		out, err = m.runner.Run(ctx, "/sbin/route", args...)
		if err == nil || looksLikeAlreadyExists(out) {
			err = nil
			break
		}
		if attempt < routeAddAttempts {
			select {
			case <-ctx.Done():
				return fmt.Errorf("route add %s via %s: %w (%s)", host, iface, ctx.Err(), out)
			case <-time.After(routeAddBackoff * time.Duration(attempt)):
			}
		}
	}
	if err != nil {
		return fmt.Errorf("route add %s via %s: %w (%s)", host, iface, err, out)
	}

	m.mu.Lock()
	m.routes[host] = entry{
		host:      host,
		iface:     iface,
		expiresAt: m.now().Add(ttl),
		ruleID:    ruleID,
		isV4:      ip.To4() != nil,
	}
	m.mu.Unlock()
	return nil
}

// InstallStatic pins a destination IP or CIDR (dest) to iface for the
// lifetime of ruleID — unlike Install, the route is never reclaimed by the
// TTL sweep; it lives until RemoveByRule/Remove drops it. A bare address
// installs a `-host` route; an "addr/bits" string installs a `-net` route.
// Re-installing the same dest with a different interface replaces it.
// Idempotent: an already-present kernel route is treated as success.
func (m *Manager) InstallStatic(ctx context.Context, dest, iface string, ruleID int64) error {
	if iface == "" {
		return fmt.Errorf("routing: empty interface")
	}
	dest, isNet, isV4, err := canonicalDest(dest)
	if err != nil {
		return err
	}

	m.mu.Lock()
	prev, had := m.routes[dest]
	m.mu.Unlock()
	if had && prev.iface != iface {
		_ = m.removeOne(ctx, dest, prev.isV4, prev.isNet)
	}

	args := []string{"-n", "add"}
	if !isV4 {
		args = append(args, "-inet6")
	}
	if isNet {
		args = append(args, "-net", dest)
	} else {
		args = append(args, "-host", dest)
	}
	args = append(args, "-interface", iface)

	out, err := m.runner.Run(ctx, "/sbin/route", args...)
	if err != nil && !looksLikeAlreadyExists(out) {
		return fmt.Errorf("route add %s via %s: %w (%s)", dest, iface, err, out)
	}

	m.mu.Lock()
	m.routes[dest] = entry{
		host:   dest,
		iface:  iface,
		ruleID: ruleID,
		isNet:  isNet,
		isV4:   isV4,
		static: true,
	}
	m.mu.Unlock()
	return nil
}

// canonicalDest is the key InstallStatic tracks dest under: a CIDR with
// host bits set (1.2.3.4/24) becomes its network (1.2.3.0/24) so `route`
// accepts it and the key is stable; a bare address stays a host.
func canonicalDest(dest string) (key string, isNet, isV4 bool, err error) {
	ip, ipnet, err := parseDest(dest)
	if err != nil {
		return "", false, false, err
	}
	isNet = ipnet != nil
	isV4 = ip.To4() != nil
	if isNet {
		return ipnet.String(), true, isV4, nil
	}
	return ip.String(), false, isV4, nil
}

// StaticRoute is one route SyncStatic should hold.
type StaticRoute struct {
	Dest   string // bare IP (host route) or CIDR (network route)
	Iface  string
	RuleID int64
}

// SyncStatic makes the static routes exactly want: each is installed (or
// moved to its interface), then every static route not in want is removed.
// Installing first means a route being split into pieces never has a gap:
// the pieces are more specific than the old route, so they take over before
// it goes, and only the carved-out hole changes path. TTL routes from the
// DNS path are never touched. Errors are per route and don't stop the rest;
// the first is returned.
func (m *Manager) SyncStatic(ctx context.Context, want []StaticRoute) error {
	keep := make(map[string]bool, len(want))
	var firstErr error
	for _, w := range want {
		key, _, _, err := canonicalDest(w.Dest)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		keep[key] = true
		if err := m.InstallStatic(ctx, w.Dest, w.Iface, w.RuleID); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	m.mu.Lock()
	var stale []string
	for key, e := range m.routes {
		if e.static && !keep[key] {
			stale = append(stale, key)
		}
	}
	m.mu.Unlock()
	for _, key := range stale {
		if err := m.Remove(ctx, key); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// parseDest interprets dest as either a bare IP (ipnet nil) or a CIDR
// (ipnet set). The returned ip is the address to test the family on.
func parseDest(dest string) (ip net.IP, ipnet *net.IPNet, err error) {
	if ip = net.ParseIP(strings.TrimSpace(dest)); ip != nil {
		return ip, nil, nil
	}
	if i, n, e := net.ParseCIDR(strings.TrimSpace(dest)); e == nil {
		return i, n, nil
	}
	return nil, nil, fmt.Errorf("routing: invalid IP/CIDR %q", dest)
}

// Extend pushes out the expiry of an already-installed route without
// touching the kernel. Used to keep a route alive while a connection is
// actively using it — an active flow doesn't re-trigger DNS, so without
// this the TTL sweep would tear the route out mid-connection. Returns
// false if the host isn't tracked (route already gone).
func (m *Manager) Extend(host string, ttl time.Duration) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.routes[host]
	if !ok {
		return false
	}
	e.expiresAt = m.now().Add(ttl)
	m.routes[host] = e
	return true
}

// Remove drops the route for a single host.
func (m *Manager) Remove(ctx context.Context, host string) error {
	m.mu.Lock()
	e, ok := m.routes[host]
	if ok {
		delete(m.routes, host)
	}
	m.mu.Unlock()
	if !ok {
		return nil
	}
	return m.removeOne(ctx, host, e.isV4, e.isNet)
}

// RemoveByRule flushes every route that was installed on behalf of ruleID.
func (m *Manager) RemoveByRule(ctx context.Context, ruleID int64) error {
	m.mu.Lock()
	var hosts []string
	for h, e := range m.routes {
		if e.ruleID == ruleID {
			hosts = append(hosts, h)
		}
	}
	m.mu.Unlock()
	var firstErr error
	for _, h := range hosts {
		if err := m.Remove(ctx, h); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// SweepExpired removes routes whose TTL has passed.
func (m *Manager) SweepExpired(ctx context.Context) int {
	now := m.now()
	m.mu.Lock()
	var stale []string
	for h, e := range m.routes {
		if e.static {
			continue // static IP/CIDR rule routes outlive the TTL sweep
		}
		if now.After(e.expiresAt) {
			stale = append(stale, h)
		}
	}
	m.mu.Unlock()
	for _, h := range stale {
		_ = m.Remove(ctx, h)
	}
	return len(stale)
}

// Flush removes every route the manager owns. Call on shutdown.
func (m *Manager) Flush(ctx context.Context) {
	m.mu.Lock()
	hosts := make([]string, 0, len(m.routes))
	for h := range m.routes {
		hosts = append(hosts, h)
	}
	m.mu.Unlock()
	for _, h := range hosts {
		_ = m.Remove(ctx, h)
	}
}

// Active returns a snapshot of current routes (for the UI).
func (m *Manager) Active() []ActiveRoute {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ActiveRoute, 0, len(m.routes))
	for _, e := range m.routes {
		out = append(out, ActiveRoute{
			Host:      e.host,
			Interface: e.iface,
			ExpiresAt: e.expiresAt,
			RuleID:    e.ruleID,
		})
	}
	return out
}

type ActiveRoute struct {
	Host      string
	Interface string
	ExpiresAt time.Time
	RuleID    int64
}

func (m *Manager) removeOne(ctx context.Context, host string, isV4, isNet bool) error {
	args := []string{"-n", "delete"}
	if !isV4 {
		args = append(args, "-inet6")
	}
	if isNet {
		args = append(args, "-net", host)
	} else {
		args = append(args, "-host", host)
	}
	out, err := m.runner.Run(ctx, "/sbin/route", args...)
	if err != nil && !looksLikeNotFound(out) {
		return fmt.Errorf("route delete %s: %w (%s)", host, err, out)
	}
	return nil
}

func looksLikeAlreadyExists(out []byte) bool {
	s := string(out)
	return strings.Contains(s, "File exists") || strings.Contains(s, "already in table")
}

func looksLikeNotFound(out []byte) bool {
	s := string(out)
	return strings.Contains(s, "not in table") || strings.Contains(s, "No such process")
}

// EnumerateInterfaces returns active non-loopback interfaces, useful
// for the UI's interface picker.
func EnumerateInterfaces() ([]Interface, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	owners := detectVPNOwners()
	var out []Interface
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		if ifc.Flags&net.FlagUp == 0 {
			continue
		}
		out = append(out, Interface{
			Name:  ifc.Name,
			Index: ifc.Index,
			MTU:   ifc.MTU,
			Flags: ifc.Flags.String(),
			Owner: owners[ifc.Name],
		})
	}
	return out, nil
}

type Interface struct {
	Name  string
	Index int
	MTU   int
	Flags string
	Owner string // best-effort label, e.g. "Tailscale", "WireGuard", "VPN: Work"
}

// detectVPNOwners labels tunnel interfaces with their owner. Two
// sources, both per-interface and accurate:
//
//  1. lsof on /Applications/X.app processes attached to the utun.
//     Skips Apple system processes (nesessionmanager etc.). Resolves
//     generic "PacketTunnel" NEPacketTunnelProvider helpers to their
//     parent .app via `ps -o command=`.
//
//  2. SystemConfiguration via scutil — picks up VPNs registered as
//     Network Services and overlays a friendlier name.
//
// We deliberately do NOT fall back to a global process scan: a
// global "v2box is running somewhere" hint applied to every utun is
// misleading (Apple's rapportd/identityservicesd own utuns too).
// Honest "—" beats wrong-but-plausible.
func detectVPNOwners() map[string]string {
	out := map[string]string{}

	// 1. lsof: per-utun owning process.
	for iface, proc := range lsofUtunOwners() {
		out[iface] = proc
	}

	// 2. SystemConfiguration mapping — overlays a friendlier name on
	// top of (or alongside) the process name.
	for iface, name := range scutilServiceMapping() {
		if existing, ok := out[iface]; ok && existing != name {
			out[iface] = name + " — " + existing
		} else {
			out[iface] = name
		}
	}

	return out
}

// lsofUtunOwners returns iface→owner-name for every utun that has a
// known owning process. Walks `lsof -nP +c 0` output (no name
// truncation) for `[ctl com.apple.net.utun_control … unit U]`.
//
// Resolution rules per utun:
//
//  1. Apple system processes (nesessionmanager, rapportd,
//     identityservicesd, configd) are *skipped* as candidates — they
//     attach to utuns owned by other apps but aren't the real owner.
//
//  2. For NetworkExtension tunnels the owner shows up as the generic
//     "PacketTunnel" (the appex binary, same name across every
//     NEPacketTunnelProvider VPN). We resolve the actual app by
//     reading the process's full path via `ps -o command= -p <pid>`
//     and extracting `/Applications/<App>.app`.
//
//  3. Anything else is reported under its own process name.
//
// Requires root for full lsof visibility; the daemon runs as root so
// this is fine in production.
func lsofUtunOwners() map[string]string {
	out := map[string]string{}
	cmd := exec.Command("/usr/sbin/lsof", "-nP", "+c", "0")
	b, err := cmd.Output()
	if err != nil {
		return out
	}
	re := regexp.MustCompile(`(\S+)\s+(\d+)\s.*\[ctl com\.apple\.net\.utun_control id \d+ unit (\d+)\]`)

	type cand struct{ proc, pid string }
	perUtun := map[string][]cand{}

	for _, m := range re.FindAllStringSubmatch(string(b), -1) {
		proc, pid := m[1], m[2]
		unit, err := strconv.Atoi(m[3])
		if err != nil || unit < 1 {
			continue
		}
		if isAppleSystemProc(proc) {
			continue
		}
		ifname := fmt.Sprintf("utun%d", unit-1)
		perUtun[ifname] = append(perUtun[ifname], cand{proc, pid})
	}

	for ifname, cs := range perUtun {
		// Prefer a candidate whose process name we can resolve back to
		// a /Applications/X.app bundle (the real VPN app). Falls
		// through to the raw process name otherwise.
		var resolved string
		for _, c := range cs {
			if name := bundleNameForPid(c.pid); name != "" {
				resolved = name
				break
			}
		}
		if resolved == "" && len(cs) > 0 {
			resolved = cs[0].proc
		}
		out[ifname] = resolved
	}
	return out
}

// isAppleSystemProc identifies Apple-shipped processes that hold open
// fds on user VPN utuns but aren't the real owners.
func isAppleSystemProc(name string) bool {
	switch name {
	case "nesessionmanager", "rapportd", "identityservicesd",
		"configd", "neagent", "mDNSResponder":
		return true
	}
	return false
}

var bundleNameRe = regexp.MustCompile(`/Applications/([^/]+)\.app`)

// bundleNameForPid returns the leaf .app name from the executable
// path of the given pid (e.g. "v2box" for
// /Applications/v2box.app/Contents/PlugIns/PacketTunnel.appex/...).
// Returns "" if the path isn't under /Applications/.
func bundleNameForPid(pid string) string {
	out, err := exec.Command("/bin/ps", "-o", "command=", "-p", pid).Output()
	if err != nil {
		return ""
	}
	if m := bundleNameRe.FindStringSubmatch(string(out)); m != nil {
		return m[1]
	}
	return ""
}

// scutilServiceMapping returns iface→service-name for every network
// service macOS knows about that has bound to a tunnel interface.
// One scutil invocation feeds a small batch script; we then parse it
// once.
func scutilServiceMapping() map[string]string {
	out := map[string]string{}

	// Step 1: list all service IPv4 keys.
	listCmd := exec.Command("/usr/sbin/scutil")
	listCmd.Stdin = strings.NewReader("list State:/Network/Service/.*/IPv4\nquit\n")
	listOut, err := listCmd.Output()
	if err != nil {
		return out
	}
	keyRe := regexp.MustCompile(`State:/Network/Service/([0-9A-Fa-f-]+)/IPv4`)
	var uuids []string
	seen := map[string]bool{}
	for _, m := range keyRe.FindAllStringSubmatch(string(listOut), -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			uuids = append(uuids, m[1])
		}
	}

	// Step 2: for each UUID, fetch InterfaceName from State and
	// UserDefinedName from Setup. Bundle into one scutil script.
	if len(uuids) == 0 {
		return out
	}
	var script strings.Builder
	for _, u := range uuids {
		script.WriteString("show State:/Network/Service/" + u + "/IPv4\n")
		script.WriteString("show Setup:/Network/Service/" + u + "\n")
	}
	script.WriteString("quit\n")
	showCmd := exec.Command("/usr/sbin/scutil")
	showCmd.Stdin = strings.NewReader(script.String())
	showOut, err := showCmd.Output()
	if err != nil {
		return out
	}

	// Parse: each "show" produces a block separated by "<dictionary>"
	// or by another show. We split on lines and walk.
	blocks := splitScutilBlocks(string(showOut))
	// blocks[i*2] is State (has InterfaceName), blocks[i*2+1] is Setup
	// (has UserDefinedName). Bail gracefully if counts don't match.
	for i, u := range uuids {
		if 2*i+1 >= len(blocks) {
			break
		}
		ifname := scutilField(blocks[2*i], "InterfaceName")
		if ifname == "" || !isTunnelName(ifname) {
			continue
		}
		name := scutilField(blocks[2*i+1], "UserDefinedName")
		if name == "" {
			name = scutilField(blocks[2*i], "ServiceID")
		}
		if name == "" {
			name = u[:8]
		}
		out[ifname] = name
	}
	return out
}

// splitScutilBlocks separates the scutil output of multiple `show`
// commands into individual top-level dictionary blocks. scutil
// dictionaries can nest (e.g. AdditionalRoutes embeds a dictionary),
// so we track brace depth instead of splitting on "<dictionary>".
func splitScutilBlocks(s string) []string {
	var blocks []string
	var cur strings.Builder
	depth := 0
	started := false
	for _, ch := range s {
		if started {
			cur.WriteRune(ch)
		}
		switch ch {
		case '{':
			if !started {
				started = true
				cur.WriteRune(ch)
			}
			depth++
		case '}':
			depth--
			if started && depth == 0 {
				blocks = append(blocks, cur.String())
				cur.Reset()
				started = false
			}
		}
	}
	return blocks
}

func scutilField(block, field string) string {
	re := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(field) + `\s*:\s*(.+?)\s*$`)
	m := re.FindStringSubmatch(block)
	if m == nil {
		return ""
	}
	return m[1]
}

func isTunnelName(name string) bool {
	return strings.HasPrefix(name, "utun") ||
		strings.HasPrefix(name, "ipsec") ||
		strings.HasPrefix(name, "ppp") ||
		strings.HasPrefix(name, "tun") ||
		strings.HasPrefix(name, "tap")
}

// SystemRoute is one row of the OS routing table (parsed from
// `netstat -rn`).
type SystemRoute struct {
	Family      string // "inet" or "inet6"
	Destination string
	Gateway     string
	Flags       string
	Interface   string
}

// ListSystemRoutes returns the IPv4 and IPv6 routing table snapshots.
// Used by the UI to show what egress paths the OS currently has —
// e.g. a new utun route appearing when a VPN connects.
func ListSystemRoutes() ([]SystemRoute, error) {
	out, err := exec.Command("/usr/sbin/netstat", "-rn").Output()
	if err != nil {
		return nil, fmt.Errorf("netstat -rn: %w", err)
	}
	return parseNetstat(out), nil
}

// parseNetstat understands the BSD netstat -rn layout used on macOS.
// Sections are introduced by "Internet:" / "Internet6:" lines, then
// a column header, then rows.
func parseNetstat(b []byte) []SystemRoute {
	var out []SystemRoute
	family := ""
	header := false
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimRight(raw, " \t\r")
		if line == "" {
			header = false
			continue
		}
		switch {
		case strings.HasPrefix(line, "Internet6:"):
			family = "inet6"
			header = false
			continue
		case strings.HasPrefix(line, "Internet:"):
			family = "inet"
			header = false
			continue
		case strings.HasPrefix(line, "Routing tables"):
			continue
		}
		if !header {
			if strings.HasPrefix(strings.TrimSpace(line), "Destination") {
				header = true
			}
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		out = append(out, SystemRoute{
			Family:      family,
			Destination: fields[0],
			Gateway:     fields[1],
			Flags:       fields[2],
			Interface:   fields[3],
		})
	}
	return out
}
