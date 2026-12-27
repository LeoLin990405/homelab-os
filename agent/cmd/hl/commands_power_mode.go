package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

func (a *appContext) cmdMode(ctx context.Context, args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{
		"confirm": false,
		"refresh": false,
	}, map[string]string{"r": "refresh"})
	if err != nil {
		return err
	}
	sub := "status"
	if len(pos) > 0 {
		sub = strings.ToLower(strings.TrimSpace(pos[0]))
	}
	switch sub {
	case "status", "":
		res, raw, err := a.client.GetPowerMode(ctx, flags["refresh"] == "true")
		if err != nil {
			return err
		}
		if a.json {
			return writeJSONRaw(a.out, raw)
		}
		return renderPowerMode(a.out, res)

	case "low-power", "low", "sleep", "eco":
		if flags["confirm"] != "true" {
			return fmt.Errorf("refusing global power mode switch to low-power without --confirm")
		}
		res, raw, err := a.client.ApplyPowerMode(ctx, "low-power", true)
		if err != nil {
			return err
		}
		if a.json {
			return writeJSONRaw(a.out, raw)
		}
		return renderPowerMode(a.out, res)

	case "full", "wake", "work":
		if flags["confirm"] != "true" {
			return fmt.Errorf("refusing global power mode switch to full without --confirm")
		}
		res, raw, err := a.client.ApplyPowerMode(ctx, "full", true)
		if err != nil {
			return err
		}
		if a.json {
			return writeJSONRaw(a.out, raw)
		}
		return renderPowerMode(a.out, res)

	default:
		return fmt.Errorf("invalid mode subcommand %q (allowed: status, low-power, full)", sub)
	}
}

func renderPowerMode(w io.Writer, res PowerModeResponse) error {
	label := "全力工作模式 (full)"
	if res.Mode == "low-power" {
		label = "低功耗休眠模式 (low-power)"
	}
	fmt.Fprintf(w, "Homelab Power Mode: %s\n", label)
	if res.CurrentWatts != nil {
		line := fmt.Sprintf("Live Power:         %.1f W", *res.CurrentWatts)
		if res.BaselineWatts != nil && res.DeltaWatts != nil {
			line += fmt.Sprintf(" (switch baseline %.1f W, delta %+.1f W)", *res.BaselineWatts, *res.DeltaWatts)
		}
		fmt.Fprintln(w, line)
	}
	fmt.Fprintf(w, "Nodes:              %d essential always-on | %d/%d elastic online\n",
		res.EssentialCount, res.ElasticOnline, res.ElasticTotal)
	if res.HDDTotal > 0 {
		fmt.Fprintf(w, "Mechanical HDDs:    %d standby / %d active (%d total)\n",
			res.HDDStandby, res.HDDActive, res.HDDTotal)
	}
	if len(res.ElasticNodes) > 0 {
		fmt.Fprintln(w, "\nELASTIC NODES")
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tSTATE\tMETHOD\tWOL MAC")
		for _, n := range res.ElasticNodes {
			st := "offline"
			if n.Online {
				st = "online"
			} else if n.Standby {
				st = "standby"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", n.ID, n.Name, st, n.SleepMethod, fallbackDash(n.WolMAC))
		}
		_ = tw.Flush()
	}
	if len(res.NASStorage) > 0 {
		fmt.Fprintln(w, "\nNAS STORAGE")
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "HOST\tNAME\tPOLICY\tDISKS")
		for _, nas := range res.NASStorage {
			pol := fmt.Sprintf("%d/%d HDD standby", nas.StandbyDisks, nas.TotalDisks)
			if nas.AllFlash {
				pol = "all-flash (always-on)"
			}
			var parts []string
			for _, d := range nas.Disks {
				parts = append(parts, fmt.Sprintf("%s:%s", d.Name, d.PowerState))
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", nas.Host, nas.Name, pol, fallbackDash(strings.Join(parts, ", ")))
		}
		_ = tw.Flush()
	}
	if len(res.LastRun) > 0 {
		fmt.Fprintln(w, "\nLAST SWITCH STEPS")
		for _, st := range res.LastRun {
			fmt.Fprintf(w, "  [%s] %-18s %-12s %s\n", st.Status, st.Step, st.Target, st.Detail)
		}
	}
	return nil
}

func fallbackDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
