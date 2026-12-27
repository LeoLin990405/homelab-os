package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

func (a *appContext) cmdVector(ctx context.Context, args []string) error {
	sub := "status"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
		rest = args[1:]
	}
	switch sub {
	case "status":
		if len(rest) > 0 {
			return fmt.Errorf("vector status takes no arguments (got %q)", rest[0])
		}
		rec, raw, err := a.client.RunAction(ctx, "knowledge.status", map[string]any{})
		if err != nil {
			return err
		}
		if a.json {
			return writeJSONRaw(a.out, raw)
		}
		return renderVectorStatus(a.out, rec.Result)
	case "run":
		flags, pos, err := parseSubFlags(rest, map[string]bool{
			"pipeline": true,
			"scope":    true,
		}, map[string]string{"p": "pipeline", "s": "scope"})
		if err != nil {
			return err
		}
		pipeline := strings.ToLower(strings.TrimSpace(flags["pipeline"]))
		if pipeline == "" && len(pos) > 0 {
			pipeline = strings.ToLower(strings.TrimSpace(pos[0]))
		}
		if pipeline == "" {
			pipeline = "lancedb"
		}
		actionArgs := map[string]any{"pipeline": pipeline}
		if sc := strings.ToLower(strings.TrimSpace(flags["scope"])); sc != "" {
			actionArgs["scope"] = sc
		}
		rec, raw, err := a.client.RunAction(ctx, "knowledge.vector_run", actionArgs)
		if err != nil {
			return err
		}
		if a.json {
			return writeJSONRaw(a.out, raw)
		}
		fmt.Fprintf(a.out, "Triggered vector workflow: pipeline=%s", pipeline)
		if sc, ok := actionArgs["scope"].(string); ok {
			fmt.Fprintf(a.out, " scope=%s", sc)
		}
		fmt.Fprintln(a.out)
		var res struct {
			Host      string          `json:"host"`
			Output    string          `json:"output"`
			Knowledge json.RawMessage `json:"knowledge"`
		}
		if json.Unmarshal(rec.Result, &res) == nil {
			if res.Host != "" || res.Output != "" {
				fmt.Fprintf(a.out, "Host: %s  Output: %s\n", orDash(res.Host), orDash(res.Output))
			}
			if len(res.Knowledge) > 0 {
				fmt.Fprintln(a.out)
				return renderVectorStatus(a.out, res.Knowledge)
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown vector subcommand %q (expected status|run)", sub)
	}
}

func renderVectorStatus(w io.Writer, raw json.RawMessage) error {
	var snap struct {
		LanceDB *struct {
			Online     bool    `json:"online"`
			Version    string  `json:"version"`
			EmbedModel string  `json:"embedModel"`
			OllamaOK   bool    `json:"ollamaOk"`
			DiskMB     float64 `json:"diskMb"`
			Sources    int     `json:"sources"`
			Chunks     int     `json:"chunks"`
			Links      int     `json:"links"`
		} `json:"lancedb"`
		Qdrant *struct {
			Online     bool   `json:"online"`
			Collection string `json:"collection"`
			Points     int    `json:"points"`
		} `json:"qdrant"`
		QMD *struct {
			Available   bool    `json:"available"`
			ActiveDocs  int     `json:"activeDocs"`
			VectorDocs  int     `json:"vectorDocs"`
			CoveragePct float64 `json:"coveragePct"`
		} `json:"qmd"`
		VectorWorkflow *struct {
			NodeID      string `json:"nodeId"`
			Status      string `json:"status"`
			OK          bool   `json:"ok"`
			Running     bool   `json:"running"`
			TimerActive bool   `json:"timerActive"`
			NextRun     string `json:"nextRun"`
			FinishedAt  string `json:"finishedAt"`
			DurationMs  int64  `json:"durationMs"`
			Embedder    *struct {
				ID            string   `json:"id"`
				Label         string   `json:"label"`
				Role          string   `json:"role"`
				Weight        int      `json:"weight"`
				Model         string   `json:"model"`
				Online        bool     `json:"online"`
				LatencyMs     *float64 `json:"latencyMs"`
				TunnelActive  *bool    `json:"tunnelActive"`
				ChunksLastRun int      `json:"chunksLastRun"`
				Error         string   `json:"error"`
			} `json:"embedder"`
			Embedders []struct {
				ID            string   `json:"id"`
				Label         string   `json:"label"`
				Role          string   `json:"role"`
				Weight        int      `json:"weight"`
				Model         string   `json:"model"`
				Online        bool     `json:"online"`
				LatencyMs     *float64 `json:"latencyMs"`
				TunnelActive  *bool    `json:"tunnelActive"`
				ChunksLastRun int      `json:"chunksLastRun"`
				Error         string   `json:"error"`
			} `json:"embedders"`
			Sources []struct {
				ID              string `json:"id"`
				Domain          string `json:"domain"`
				Total           int    `json:"total"`
				Indexed         int    `json:"indexed"`
				Pending         int    `json:"pending"`
				UpsertedLastRun int    `json:"upsertedLastRun"`
				ChunksLastRun   int    `json:"chunksLastRun"`
				Error           string `json:"error"`
			} `json:"sources"`
			MemfwAdapter *struct {
				OK          bool   `json:"ok"`
				Admitted    int    `json:"admitted"`
				Synced      int    `json:"synced"`
				FinishedAt  string `json:"finishedAt"`
				TimerActive bool   `json:"timerActive"`
			} `json:"memfwAdapter"`
			Errors []string `json:"errors"`
		} `json:"vectorWorkflow"`
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		return fmt.Errorf("decode knowledge snapshot: %w", err)
	}

	if wf := snap.VectorWorkflow; wf != nil {
		fmt.Fprintf(w, "Vector Workflow (%s): status=%s  timer=%v  last_finished=%s  duration=%.1fs\n",
			orDash(wf.NodeID), strings.ToUpper(orDash(wf.Status)), wf.TimerActive, orDash(wf.FinishedAt), float64(wf.DurationMs)/1000.0)
		if len(wf.Embedders) > 0 {
			for _, emb := range wf.Embedders {
				lat := "-"
				if emb.LatencyMs != nil {
					lat = fmt.Sprintf("%.1fms", *emb.LatencyMs)
				}
				state := "STANDBY"
				if emb.Online {
					state = "ONLINE"
				} else if emb.Role == "primary" {
					state = "OFFLINE"
				}
				fmt.Fprintf(w, "Embedder [%s/w%d]: %s (%s)  state=%s  latency=%s  last_chunks=%d\n",
					orDash(emb.Role), max(1, emb.Weight), orDash(emb.Label), orDash(emb.Model), state, lat, emb.ChunksLastRun)
			}
		} else if emb := wf.Embedder; emb != nil {
			lat := "-"
			if emb.LatencyMs != nil {
				lat = fmt.Sprintf("%.1fms", *emb.LatencyMs)
			}
			tun := "-"
			if emb.TunnelActive != nil {
				if *emb.TunnelActive {
					tun = "active"
				} else {
					tun = "down"
				}
			}
			state := "OFFLINE"
			if emb.Online {
				state = "ONLINE"
			}
			fmt.Fprintf(w, "Embedder: %s (%s)  state=%s  latency=%s  tunnel=%s\n",
				orDash(emb.Label), orDash(emb.Model), state, lat, tun)
			if emb.Error != "" {
				fmt.Fprintf(w, "Embedder Error: %s\n", emb.Error)
			}
		}
		if len(wf.Sources) > 0 {
			fmt.Fprintln(w)
			tw := newTabWriter(w)
			fmt.Fprintln(tw, "SOURCE\tDOMAIN\tINDEXED\tTOTAL\tPENDING\tLAST_DOCS\tLAST_CHUNKS")
			for _, s := range wf.Sources {
				fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%d\t%d\t%d\n",
					s.ID, orDash(s.Domain), s.Indexed, s.Total, s.Pending, s.UpsertedLastRun, s.ChunksLastRun)
			}
			_ = tw.Flush()
		}
		if wf.MemfwAdapter != nil {
			fmt.Fprintf(w, "\nmemfw->Qdrant Adapter: ok=%v  synced=%d/%d  timer=%v  finished=%s\n",
				wf.MemfwAdapter.OK, wf.MemfwAdapter.Synced, wf.MemfwAdapter.Admitted, wf.MemfwAdapter.TimerActive, orDash(wf.MemfwAdapter.FinishedAt))
		}
		for _, e := range wf.Errors {
			fmt.Fprintf(w, "Error: %s\n", e)
		}
	} else {
		fmt.Fprintln(w, "Vector Workflow: not configured on knowledgeHost")
	}

	if snap.LanceDB != nil {
		fmt.Fprintf(w, "LanceDB: online=%v  sources=%d  chunks=%d  links=%d  disk=%.2fMB  model=%s\n",
			snap.LanceDB.Online, snap.LanceDB.Sources, snap.LanceDB.Chunks, snap.LanceDB.Links, snap.LanceDB.DiskMB, orDash(snap.LanceDB.EmbedModel))
	}
	if snap.Qdrant != nil {
		fmt.Fprintf(w, "Qdrant:  online=%v  points=%d  collection=%s\n",
			snap.Qdrant.Online, snap.Qdrant.Points, orDash(snap.Qdrant.Collection))
	}
	if snap.QMD != nil {
		fmt.Fprintf(w, "QMD:     available=%v  vectors=%d/%d (%.1f%%)\n",
			snap.QMD.Available, snap.QMD.VectorDocs, snap.QMD.ActiveDocs, snap.QMD.CoveragePct)
	}
	return nil
}
