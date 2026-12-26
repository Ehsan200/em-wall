package main

import (
	"context"
	"fmt"
	"log"

	"github.com/ehsan/em-wall/core/decision"
	"github.com/ehsan/em-wall/core/ipc"
)

// The power switch: em-wall on, blocks only, or off, without uninstalling.
//
// Turning off only the system DNS hijack is not "off": IP/CIDR rule
// routes, FakeIP host routes and already-open proxied connections all keep
// carrying traffic with no DNS involved, and apps that cached a FakeIP keep
// using it. So leaving ModeOn:
//
//   - sets the decision engine's mode, so no query installs a new route
//     (blocks-only still answers block rules; off answers nothing);
//   - removes every kernel route em-wall installed;
//   - closes every open proxied connection, so apps reconnect directly.
//
// Off additionally puts the pre-hijack system DNS back and lifts the
// encrypted-DNS pf block — both keep their own preference
// (system_dns_active, block_encrypted_dns) so turning back on restores
// them as they were. Blocks-only keeps the hijack and pf: blocking needs
// them.
//
// The mode is the "power" setting, so a daemon restart keeps it. xray and
// the probers keep running: they carry no user traffic, and switching back
// is instant because nothing has to start again.

const powerSetting = "power"

func parsePower(s string) (decision.Mode, bool) {
	switch s {
	case ipc.PowerOn, "":
		return decision.ModeOn, true
	case ipc.PowerBlocksOnly:
		return decision.ModeBlocksOnly, true
	case ipc.PowerOff:
		return decision.ModeOff, true
	}
	return decision.ModeOn, false
}

func powerName(m decision.Mode) string {
	switch m {
	case decision.ModeBlocksOnly:
		return ipc.PowerBlocksOnly
	case decision.ModeOff:
		return ipc.PowerOff
	}
	return ipc.PowerOn
}

func (d *handlerDeps) mode() decision.Mode {
	if d.engine == nil {
		return decision.ModeOn
	}
	return d.engine.Mode()
}

// paused: switched fully off — no DNS hijack, no pf block.
func (d *handlerDeps) paused() bool { return d.mode() == decision.ModeOff }

// routesOff: route rules don't apply (off or blocks-only), so nothing may
// install a route.
func (d *handlerDeps) routesOff() bool { return d.mode() != decision.ModeOn }

func (d *handlerDeps) setPower(ctx context.Context, name string) error {
	to, ok := parsePower(name)
	if !ok {
		return fmt.Errorf("unknown power mode %q (want %s, %s or %s)", name, ipc.PowerOn, ipc.PowerBlocksOnly, ipc.PowerOff)
	}
	from := d.mode()
	if to == from {
		return nil
	}
	if err := d.store.SetSetting(ctx, powerSetting, powerName(to)); err != nil {
		return err
	}
	// Engine first: from here on no query can install a new route.
	d.engine.SetMode(to)

	var errs []error
	if to != decision.ModeOn {
		d.flushRoutes(ctx)
		if d.xraySup != nil {
			if n := d.xraySup.live.closeAll(); n > 0 {
				log.Printf("em-walld: power %s: closed %d proxied connection(s)", powerName(to), n)
			}
		}
	}
	switch {
	case to == decision.ModeOff:
		d.hijackOff(ctx)
	case from == decision.ModeOff:
		errs = d.hijackOn(ctx)
	default:
		// on ↔ blocks-only: the hijack stays, but apps hold FakeIPs (or
		// real addresses) from the other mode; make them ask again.
		flushDNSCache()
	}
	if to == decision.ModeOn {
		d.reconcileIPRoutes(ctx)
	}
	d.calls.kick() // measure again, or note that everything is direct now
	d.mapHist.event(ipc.MapEventPower, powerName(to))
	log.Printf("em-walld: power %s → %s", powerName(from), powerName(to))
	if len(errs) > 0 {
		// The mode change itself happened; what failed is retried by the
		// activation watcher as it is after boot.
		return fmt.Errorf("switched %s, but %v", powerName(to), errs)
	}
	return nil
}

// hijackOff puts the system DNS and pf back as they were before em-wall.
func (d *handlerDeps) hijackOff(ctx context.Context) {
	if d.sysDNS != nil {
		if active, _ := d.sysDNS.IsActive(); active {
			if err := d.restoreSystemDNSBackup(ctx); err != nil {
				log.Printf("em-walld: power off: restore system DNS: %v", err)
			}
		} else {
			flushDNSCache() // apps must drop FakeIP answers they cached
		}
	}
	if d.pf != nil && d.pf.Enabled() {
		if err := d.pf.Disable(ctx); err != nil {
			log.Printf("em-walld: power off: pf disable: %v", err)
		}
	}
}

// hijackOn brings back the system DNS hijack and pf block per their
// preferences.
func (d *handlerDeps) hijackOn(ctx context.Context) []error {
	var errs []error
	if v, _ := d.store.GetSetting(ctx, "block_encrypted_dns", "true"); v == "true" && d.pf != nil {
		if err := d.pf.Enable(ctx); err != nil {
			errs = append(errs, fmt.Errorf("pf enable: %w", err))
		}
	}
	if v, _ := d.store.GetSetting(ctx, "system_dns_active", "true"); v == "true" {
		if err := d.activateSystemDNS(ctx); err != nil {
			errs = append(errs, fmt.Errorf("system DNS: %w", err))
		}
	}
	return errs
}
