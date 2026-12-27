package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

func (a *appContext) cmdUpdates(ctx context.Context, args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{
		"refresh": false,
	}, map[string]string{"r": "refresh"})
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("updates takes no positional arguments (got %q)", pos[0])
	}
	res, raw, err := a.client.GetUpdates(ctx, flags["refresh"] == "true")
	if err != nil {
		return err
	}
	if a.json {
		return writeJSONRaw(a.out, raw)
	}
	return renderFleetUpdates(a.out, res)
}

func (a *appContext) cmdUpgrade(ctx context.Context, args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{
		"confirm":   false,
		"all-ready": false,
	}, nil)
	if err != nil {
		return err
	}
	allReady := flags["all-ready"] == "true"
	confirm := flags["confirm"] == "true"

	if allReady && len(pos) > 0 {
		return errors.New("usage: hl upgrade <host|--all-ready> [--confirm] (cannot combine host and --all-ready)")
	}
	if !allReady && len(pos) != 1 {
		return errors.New("usage: hl upgrade <host|--all-ready> [--confirm]")
	}
	host := ""
	if len(pos) == 1 {
		host = strings.TrimSpace(pos[0])
	}
	res, raw, err := a.client.PostUpgrade(ctx, host, confirm, allReady)
	if err != nil {
		return err
	}
	if a.json {
		return writeJSONRaw(a.out, raw)
	}
	return renderUpgradeTrigger(a.out, res)
}

func renderFleetUpdates(w io.Writer, res FleetUpdatesResponse) error {
	s := res.Summary
	cacheTag := "live"
	if res.Cached {
		cacheTag = "cached"
	}
	fmt.Fprintf(w, "Fleet Updates (%s): %d/%d online | upgradable=%d (%d pkgs) | ready=%d needs_sudo=%d guarded=%d advisory=%d readonly=%d running=%d\n",
		cacheTag, s.OnlineHosts, s.TotalHosts, s.UpgradableHosts, s.TotalPackages,
		s.ReadyHosts, s.NeedsSudoHosts, s.GuardedHosts, s.AdvisoryHosts, s.ReadonlyHosts, s.RunningJobs)

	if len(res.Hosts) == 0 {
		fmt.Fprintln(w, "  (no hosts reported)")
		return nil
	}
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "HOST\tNAME\tOS/MGR\tPERMISSION\tTIER\tUPDATES\tNOTE/JOB")
	for _, h := range res.Hosts {
		osMgr := orDash(h.OS)
		if h.Manager != "" && h.Manager != "none" {
			osMgr += "/" + h.Manager
		}
		perm := orDash(h.Permission)
		if !h.Online {
			perm = "offline"
		}
		note := "-"
		switch {
		case h.LastUpgradeJob != nil:
			note = fmt.Sprintf("%s (%s)", h.LastUpgradeJob.ID, strings.ToUpper(h.LastUpgradeJob.Status))
		case h.Error != "":
			note = trunc(oneLine(h.Error), 34)
		case h.AdvisoryNote != "":
			note = trunc(oneLine(h.AdvisoryNote), 34)
		case h.Permission == "needs_sudo":
			note = "configure scoped sudoers"
		case h.RequiresConfirm && h.UpgradableCount > 0:
			note = "requires --confirm"
		case h.CanUpgrade && h.UpgradableCount > 0:
			note = "ready to upgrade"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%s\n",
			h.ID, trunc(orDash(h.Name), 22), osMgr, perm, orDash(h.RiskTier), h.UpgradableCount, note)
	}
	return tw.Flush()
}

func renderUpgradeTrigger(w io.Writer, res UpgradeTriggerResponse) error {
	fmt.Fprintf(w, "Upgrade Dispatched: %d job(s) started, %d skipped\n", len(res.Jobs), len(res.Skipped))
	if len(res.Jobs) > 0 {
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  JOB_ID\tHOST\tSTATUS\tLABEL/CMD")
		for _, j := range res.Jobs {
			desc := j.Cmd
			if j.Label != "" {
				desc = j.Label
			}
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", j.ID, j.Host, strings.ToUpper(orDash(j.Status)), trunc(orDash(desc), 48))
		}
		_ = tw.Flush()
	}
	if len(res.Skipped) > 0 {
		fmt.Fprintln(w, "\nSkipped:")
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  HOST\tREASON")
		for _, sk := range res.Skipped {
			fmt.Fprintf(tw, "  %s\t%s\n", sk.Host, trunc(sk.Reason, 64))
		}
		_ = tw.Flush()
	}
	return nil
}
