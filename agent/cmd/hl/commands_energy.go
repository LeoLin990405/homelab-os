package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// isEnergyAliasArgs reports whether `hl power ...` was invoked as the read-only
// energy alias (`hl power [--refresh|-r]`) rather than `hl power <host> <wake|reboot>`.
func isEnergyAliasArgs(args []string) bool {
	if len(args) == 0 {
		return true
	}
	for _, a := range args {
		if a == "--refresh" || a == "-r" || strings.HasPrefix(a, "--refresh=") {
			continue
		}
		return false
	}
	return true
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func (a *appContext) cmdEnergy(ctx context.Context, args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{
		"refresh": false,
	}, map[string]string{"r": "refresh"})
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("energy takes no positional arguments (got %q)", pos[0])
	}
	res, raw, err := a.client.GetEnergy(ctx, flags["refresh"] == "true")
	if err != nil {
		return err
	}
	if a.json {
		return writeJSONRaw(a.out, raw)
	}
	return renderFleetEnergy(a.out, res)
}

func renderFleetEnergy(w io.Writer, res FleetEnergyResponse) error {
	if !res.Configured {
		fmt.Fprintln(w, "Fleet Energy: not configured (set energy.z2mWsUrl in Hub site.json)")
		return nil
	}
	s := res.Summary
	cur := strings.TrimSpace(res.Currency)
	if cur == "" {
		cur = "¥"
	}
	bridge := strings.TrimSpace(res.BridgeState)
	if bridge == "" {
		if res.Online {
			bridge = "online"
		} else {
			bridge = "offline"
		}
	}

	dedupNote := ""
	if s.ExcludedPlugCount > 0 {
		dedupNote = fmt.Sprintf(", %d root + %d sub-plugs deduped", s.RootPlugCount, s.ExcludedPlugCount)
	}
	fmt.Fprintf(w, "Total Power:          %.1f W (avg %.1f V, %.2f A, %d/%d plugs online%s)\n",
		s.TotalPowerW, s.AvgVoltageV, s.TotalCurrentA, s.OnlinePlugs, s.PlugCount, dedupNote)
	fmt.Fprintf(w, "Today / Est Daily:    %.2f / %.2f kWh (est %s%.2f/day @ %s%.2f/kWh)\n",
		s.TodayKwh, s.EstDailyKwh, cur, s.EstDailyCost, cur, res.TariffRmbPerKwh)
	fmt.Fprintf(w, "Est Monthly:          %.1f kWh (%s%.2f/mo)\n",
		s.EstMonthlyKwh, cur, s.EstMonthlyCost)
	fmt.Fprintf(w, "24h Peak / Last 24h:  %.1f W / %.2f kWh | Cumulative: %.2f kWh\n",
		s.PeakPower24hW, s.Last24hKwh, s.TotalEnergyKwh)
	fmt.Fprintf(w, "Bridge State:         %s\n", bridge)
	if msg := oneLine(res.Error); msg != "" {
		fmt.Fprintf(w, "Notice:               %s\n", msg)
	}

	if len(res.Plugs) == 0 {
		fmt.Fprintln(w, "\n  (no smart plugs reported)")
		return nil
	}

	fmt.Fprintln(w)
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "PLUG\tALIAS\tSTATE\tPOWER\tSHARE\tENERGY\tVOLTAGE\tCURRENT\tTEMP\tLQI")
	for _, p := range res.Plugs {
		volt := "-"
		if p.VoltageV > 0 {
			volt = fmt.Sprintf("%.1fV", p.VoltageV)
		}
		curr := fmt.Sprintf("%.2fA", p.CurrentA)
		temp := "-"
		if p.TempC != nil {
			temp = fmt.Sprintf("%.0fC", *p.TempC)
		}
		lqi := "-"
		if p.LQI != nil {
			lqi = fmt.Sprintf("%d", *p.LQI)
		}
		alias := orDash(oneLine(p.Alias))
		if p.ExcludedFromTotal {
			alias = "↳ " + alias
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%.1fW\t%.1f%%\t%.2fkWh\t%s\t%s\t%s\t%s\n",
			p.ID, trunc(alias, 24), strings.ToUpper(orDash(p.State)),
			p.PowerW, p.SharePct, p.EnergyKwh, volt, curr, temp, lqi)
	}
	return tw.Flush()
}
