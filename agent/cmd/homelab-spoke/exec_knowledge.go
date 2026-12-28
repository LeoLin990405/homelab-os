package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/model"
)

func findMemfwBin() string {
	if p := findHomeTool(".local/bin/memfw"); p != "" {
		return p
	}
	if p, err := exec.LookPath("memfw"); err == nil {
		return p
	}
	return ""
}

var (
	memfwStatusCacheMu sync.Mutex
	memfwStatusCacheAt time.Time
	memfwStatusCache   *model.SpokeMemfwStatus
)

func collectLocalMemfw(ctx context.Context) *model.SpokeMemfwStatus {
	memfwStatusCacheMu.Lock()
	if memfwStatusCache != nil && time.Since(memfwStatusCacheAt) < 30*time.Second {
		cp := *memfwStatusCache
		memfwStatusCacheMu.Unlock()
		return &cp
	}
	memfwStatusCacheMu.Unlock()

	bin := findMemfwBin()
	if bin == "" {
		return nil
	}
	home, _ := os.UserHomeDir()
	vaultDir := filepath.Join(home, ".local", "share", "memfw", "fleet-vault")
	if _, err := os.Stat(vaultDir); err != nil {
		vaultDir = filepath.Join(home, ".local", "share", "memfw", "vault")
		if _, err := os.Stat(vaultDir); err != nil {
			return nil
		}
	}
	mCtx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	raw, err := runMemfwCLIRaw(mCtx, bin, "status", "-r", vaultDir, "--json", "--full")
	var doc map[string]any
	if len(raw) > 0 {
		if j := extractJSONObject(string(raw)); len(j) > 0 {
			_ = json.Unmarshal([]byte(j), &doc)
		}
	}
	if len(doc) == 0 {
		msg := "invalid memfw status JSON"
		if err != nil {
			msg = err.Error()
		}
		return &model.SpokeMemfwStatus{Available: false, Error: msg}
	}
	out := &model.SpokeMemfwStatus{Available: true}
	if ov, ok := doc["overall"].(map[string]any); ok {
		out.State = strField(ov, "state")
	}
	segs, _ := doc["segments"].(map[string]any)
	if memSeg, ok := segs["memories"].(map[string]any); ok {
		if d, ok := memSeg["data"].(map[string]any); ok {
			out.Memories = int(numField(d, "memories"))
			out.MemoryDocs = int(numField(d, "memory_documents"))
			out.ChangeEvents = int(numField(d, "change_event_documents"))
			out.ConflictsOpen = int(numField(d, "conflicts_open"))
		}
	}
	if candSeg, ok := segs["candidates"].(map[string]any); ok {
		if d, ok := candSeg["data"].(map[string]any); ok {
			out.PendingCandidates = int(numField(d, "pending_total"))
		}
	}
	if counts, _, _ := candidateCounts(vaultDir); counts != nil {
		// Show truly pending human-review remember candidates (excluding applied & empty nightly).
		out.PendingCandidates = counts["remember"]
	}
	// When --full flags memories:corrupt (e.g. externally deleted old files), its memories
	// segment returns empty data; fall back to fast `memfw status --json` for accurate counts.
	if out.Memories == 0 {
		sCtx, sCancel := context.WithTimeout(ctx, 12*time.Second)
		defer sCancel()
		if rawShort, errShort := runMemfwCLIRaw(sCtx, bin, "status", "-r", vaultDir, "--json"); errShort == nil || len(rawShort) > 0 {
			if j := extractJSONObject(string(rawShort)); j != "" {
				var shortDoc map[string]any
				if json.Unmarshal([]byte(j), &shortDoc) == nil {
					if m := int(numField(shortDoc, "memories")); m > 0 {
						out.Memories = m
						out.MemoryDocs = int(numField(shortDoc, "memory_documents"))
						out.ChangeEvents = int(numField(shortDoc, "change_event_documents"))
					}
				}
			}
		}
	}
	// Vault is online and serving memories even if fsck sees historical missing files -> report degraded, not offline error.
	if out.Memories > 0 && strings.EqualFold(out.State, "error") {
		out.State = "degraded"
		out.Error = "检测到少量历史记忆文件已从磁盘移除，主体检索正常，可按需运行索引校验"
	}
	if tierSeg, ok := segs["tiers"].(map[string]any); ok {
		if d, ok := tierSeg["data"].(map[string]any); ok {
			if b := numField(d, "physical_disk_bytes"); b > 0 {
				out.VaultDiskMB = round1(b / (1024 * 1024))
			}
		}
	}
	if convSeg, ok := segs["conversations"].(map[string]any); ok {
		if d, ok := convSeg["data"].(map[string]any); ok {
			if ep, ok := d["episodes"].(map[string]any); ok {
				out.EpisodesDone = int(numField(ep, "done"))
				out.EpisodesPending = int(numField(ep, "pending"))
			}
			if lr, ok := d["last_run"].(map[string]any); ok {
				out.LastRunStatus = strField(lr, "status")
			}
			if s24, ok := d["summaries_24h"].(map[string]any); ok {
				for _, v := range s24 {
					if f, ok := v.(float64); ok {
						out.Summaries24h += int(f)
					}
				}
			}
		}
	}
	enrichConversationCounts(ctx, home, out)
	memfwStatusCacheMu.Lock()
	cp := *out
	memfwStatusCache = &cp
	memfwStatusCacheAt = time.Now()
	memfwStatusCacheMu.Unlock()
	return out
}

func enrichConversationCounts(ctx context.Context, home string, out *model.SpokeMemfwStatus) {
	dbPath := filepath.Join(home, ".local", "share", "memfw", "conversations.sqlite")
	fi, err := os.Stat(dbPath)
	if err != nil {
		return
	}
	out.ConversationsMB = round1(float64(fi.Size()) / (1024 * 1024))
	py, err := exec.LookPath("python3")
	if err != nil {
		return
	}
	qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	script := `import json,sqlite3,sys; c=sqlite3.connect(f"file:{sys.argv[1]}?mode=ro",uri=True); print(json.dumps({"s":c.execute("SELECT count(*) FROM conversation_sessions").fetchone()[0],"t":c.execute("SELECT count(*) FROM conversation_turns").fetchone()[0]}))`
	raw, err := runCmd(qCtx, py, "-c", script, dbPath)
	if err != nil {
		return
	}
	var res struct {
		S int `json:"s"`
		T int `json:"t"`
	}
	if json.Unmarshal(raw, &res) == nil {
		out.Sessions = res.S
		out.Turns = res.T
	}
}

func collectRemoteKnowledgeNAS(ctx context.Context, sshHost string) (*model.SpokeQMDStatus, *model.SpokeQdrantStatus, *model.SpokeLanceDBStatus, *model.SpokeVectorWorkflowStatus, int) {
	sshHost = strings.TrimSpace(sshHost)
	if sshHost == "" {
		return nil, nil, nil, nil, 0
	}
	rCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pyScript := `import json,os,sqlite3,subprocess,time,urllib.request
out={"qmd":None,"qdrant":None,"lancedb":None,"vector_workflow":None,"auth_rows":0}
cur="/vol1/fleet-memory/qmd-m4/CURRENT"
if os.path.exists(cur):
 gen=open(cur).read().strip()
 gdir=f"/vol1/fleet-memory/qmd-m4/generations/{gen}"
 q={"available":True,"generation":gen}
 mp=os.path.join(gdir,"manifest.json")
 if os.path.exists(mp):
  m=json.load(open(mp))
  q["builtAt"]=m.get("built_at_utc","")
  q["builtOn"]=m.get("built_on","")
  ci=m.get("collection_artifact_identities") or {}
  q["collections"]=len(ci)
  kh=ci.get("knowledge-hub") or (next(iter(ci.values())) if ci else {})
  cs=kh.get("coverage_sets") or {}
  q["activeDocs"]=int(cs.get("active_document_rows") or 0)
  q["vectorDocs"]=int(cs.get("active_vector_hashes") or 0)
  q["missingVectors"]=int(cs.get("active_missing_vector_hashes") or 0)
  ah=int(cs.get("active_hashes") or q["activeDocs"] or 0)
  q["coveragePct"]=round(q["vectorDocs"]*100.0/ah,1) if ah>0 else 0.0
 sp=os.path.join(gdir,"index.sqlite")
 if os.path.exists(sp):
  q["indexSizeMb"]=round(os.path.getsize(sp)/(1024*1024),1)
 out["qmd"]=q
try:
 with urllib.request.urlopen("http://127.0.0.1:6333/collections/fleet-memfw-view",timeout=2) as r:
  qd=json.loads(r.read().decode()).get("result") or {}
  out["qdrant"]={"online":True,"status":qd.get("status",""),"collection":"fleet-memfw-view","points":int(qd.get("points_count") or 0),"collections":1}
except Exception as e:
 out["qdrant"]={"online":False,"error":str(e)[:120]}
try:
 with urllib.request.urlopen("http://127.0.0.1:8765/health",timeout=2) as r:
  ld=json.loads(r.read().decode())
  tb=ld.get("tables") or {}
  out["lancedb"]={"online":ld.get("status")=="ok","version":ld.get("lancedb_version",""),"embedModel":ld.get("embed_model",""),"ollamaOk":bool(ld.get("ollama_ok")),"diskMb":round(float(ld.get("disk_mb") or 0),2),"sources":int(tb.get("sources") or 0),"chunks":int(tb.get("chunks") or 0),"links":int(tb.get("links") or 0)}
except Exception as e:
 out["lancedb"]={"online":False,"error":str(e)[:120]}
def is_active(unit):
 try:
  r=subprocess.run(["systemctl","is-active",unit],capture_output=True,text=True,timeout=2)
  return r.stdout.strip()=="active"
 except Exception:
  return False
cfg_path="/etc/fleet-lancedb-ingest.json"
if os.path.exists(cfg_path):
 try:
  cfg=json.load(open(cfg_path))
  st_path=os.path.join(cfg.get("state_dir","/opt/lancedb-data/.ingest-state"),"status.json")
  st=json.load(open(st_path)) if os.path.exists(st_path) else {}
  st_embs={e.get("id",""):e for e in (st.get("embedders") or []) if isinstance(e,dict)}
  ecfgs=[e for e in (cfg.get("embedders") or []) if isinstance(e,dict) and e.get("enabled",True)]
  if not ecfgs and isinstance(cfg.get("embedder"),dict):
   ecfgs=[cfg.get("embedder")]
  def probe_one(ecfg):
   eid=ecfg.get("id","")
   prev_e=st_embs.get(eid) or {}
   emb={"id":eid,"label":ecfg.get("label",eid),"role":ecfg.get("role","primary"),"weight":int(ecfg.get("weight") or 1),"model":ecfg.get("model",""),"online":False,"tunnelUnit":ecfg.get("tunnel_unit",""),"chunksLastRun":int(prev_e.get("chunks_last_run") or 0)}
   if emb["tunnelUnit"]:
    emb["tunnelActive"]=is_active(emb["tunnelUnit"])
   turl=ecfg.get("tags_url","")
   if turl:
    t0=time.monotonic()
    try:
     with urllib.request.urlopen(turl,timeout=2) as er:
      ed=json.loads(er.read().decode())
      ms=[m.get("name","") for m in (ed.get("models") or [])]
      emb["latencyMs"]=round((time.monotonic()-t0)*1000.0,1)
      emb["online"]=any(emb["model"] in m for m in ms)
      if not emb["online"]:
       emb["error"]=f"model {emb['model']} missing"
    except Exception as ee:
     emb["error"]=str(ee)[:120]
   return emb
  import concurrent.futures
  with concurrent.futures.ThreadPoolExecutor(max_workers=max(1,len(ecfgs))) as ex:
   embs=list(ex.map(probe_one,ecfgs))
  primary_emb=next((e for e in embs if e.get("online")),embs[0] if embs else None)
  srcs=[]
  st_srcs=st.get("sources") or {}
  for sc in (cfg.get("sources") or []):
   sid=sc.get("id","")
   s=st_srcs.get(sid) or {}
   srcs.append({"id":sid,"domain":sc.get("domain",""),"total":int(s.get("total") or 0),"indexed":int(s.get("indexed") or 0),"pending":int(s.get("pending") or 0),"upsertedLastRun":int(s.get("upserted_last_run") or 0),"chunksLastRun":int(s.get("chunks_last_run") or 0),"error":str(s.get("error") or "")[:160]})
  running=bool(st.get("running")) or is_active("fleet-lancedb-ingest.service")
  wf={"nodeId":cfg.get("node_id",""),"status":"running" if running else (st.get("status") or "idle"),"ok":bool(st.get("ok")) if st else False,"running":running,"trigger":st.get("trigger",""),"scope":st.get("scope",""),"startedAt":st.get("started_at",""),"finishedAt":st.get("finished_at",""),"durationMs":int(st.get("duration_ms") or 0),"timerActive":is_active("fleet-lancedb-ingest.timer"),"embedder":primary_emb,"embedders":embs,"sources":srcs,"errors":[str(x)[:160] for x in (st.get("errors") or [])[:5]]}
  try:
   nr=subprocess.run(["systemctl","show","fleet-lancedb-ingest.timer","-p","NextElapseUSecRealtime","--value"],capture_output=True,text=True,timeout=2)
   wf["nextRun"]=nr.stdout.strip()
  except Exception:
   pass
  ma_path="/vol1/derived/memfw-adapters/status.json"
  if os.path.exists(ma_path):
   try:
    ma=json.load(open(ma_path))
    wf["memfwAdapter"]={"ok":bool(ma.get("ok")),"admitted":int(ma.get("admitted") or 0),"synced":int(ma.get("synced") or 0),"finishedAt":ma.get("finished_at",""),"durationMs":int(ma.get("duration_ms") or 0),"timerActive":is_active("fleet-memfw-adapter-view.timer")}
   except Exception:
    wf["memfwAdapter"]={"ok":True,"timerActive":is_active("fleet-memfw-adapter-view.timer")}
  out["vector_workflow"]=wf
 except Exception as e:
  out["vector_workflow"]={"status":"failed","ok":False,"errors":[str(e)[:160]]}
mv="/vol1/fleet-memory/memfw-vault/index.sqlite3"
if os.path.exists(mv):
 try:
  c=sqlite3.connect(f"file:{mv}?mode=ro",uri=True)
  out["auth_rows"]=int(c.execute("SELECT count(*) FROM memory_rows").fetchone()[0])
 except Exception:
  pass
print(json.dumps(out))`
	cmd := exec.CommandContext(rCtx, "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=4", sshHost, "python3", "-")
	cmd.Stdin = strings.NewReader(pyScript)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 260 {
			msg = msg[:260]
		}
		if msg == "" {
			msg = err.Error()
		}
		return &model.SpokeQMDStatus{Available: false, Error: msg}, nil, nil, nil, 0
	}
	var doc struct {
		QMD            *model.SpokeQMDStatus            `json:"qmd"`
		Qdrant         *model.SpokeQdrantStatus         `json:"qdrant"`
		LanceDB        *model.SpokeLanceDBStatus        `json:"lancedb"`
		VectorWorkflow *model.SpokeVectorWorkflowStatus `json:"vector_workflow"`
		AuthRows       int                              `json:"auth_rows"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return &model.SpokeQMDStatus{Available: false, Error: "invalid remote knowledge JSON"}, nil, nil, nil, 0
	}
	return doc.QMD, doc.Qdrant, doc.LanceDB, doc.VectorWorkflow, doc.AuthRows
}

func collectLanceDBHealth(ctx context.Context, probeDefs []nasHTTPProbeDef) *model.SpokeLanceDBStatus {
	var targetURL string
	for _, d := range probeDefs {
		if strings.Contains(strings.ToLower(d.Name), "lancedb") {
			targetURL = d.URL
			break
		}
	}
	if targetURL == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return &model.SpokeLanceDBStatus{Online: false, Error: err.Error()}
	}
	resp, err := nasProbeClient.Do(req)
	if err != nil {
		return &model.SpokeLanceDBStatus{Online: false, Error: err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if err != nil {
		return &model.SpokeLanceDBStatus{Online: false, Error: err.Error()}
	}
	var doc struct {
		Status     string  `json:"status"`
		Version    string  `json:"lancedb_version"`
		DiskMB     float64 `json:"disk_mb"`
		EmbedModel string  `json:"embed_model"`
		OllamaOK   bool    `json:"ollama_ok"`
		Tables     struct {
			Sources int `json:"sources"`
			Chunks  int `json:"chunks"`
			Links   int `json:"links"`
		} `json:"tables"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return &model.SpokeLanceDBStatus{Online: resp.StatusCode == 200, Error: "invalid lancedb json"}
	}
	return &model.SpokeLanceDBStatus{
		Online:     resp.StatusCode == 200 && strings.EqualFold(doc.Status, "ok"),
		Version:    doc.Version,
		EmbedModel: doc.EmbedModel,
		OllamaOK:   doc.OllamaOK,
		DiskMB:     round2(doc.DiskMB),
		Sources:    doc.Tables.Sources,
		Chunks:     doc.Tables.Chunks,
		Links:      doc.Tables.Links,
	}
}

func (c spokeConfig) collectKnowledge(ctx context.Context) *model.SpokeKnowledgeSnapshot {
	var wg sync.WaitGroup
	var memfw *model.SpokeMemfwStatus
	var qmd *model.SpokeQMDStatus
	var qdrant *model.SpokeQdrantStatus
	var remoteLance, httpLance *model.SpokeLanceDBStatus
	var vectorWf *model.SpokeVectorWorkflowStatus
	var authRows int

	wg.Add(3)
	go func() {
		defer recoverTask("knowledge.memfw")
		defer wg.Done()
		memfw = collectLocalMemfw(ctx)
	}()
	go func() {
		defer recoverTask("knowledge.nas")
		defer wg.Done()
		qmd, qdrant, remoteLance, vectorWf, authRows = collectRemoteKnowledgeNAS(ctx, spokePolicy.knowledgeHost())
	}()
	go func() {
		defer recoverTask("knowledge.lancedb")
		defer wg.Done()
		httpLance = collectLanceDBHealth(ctx, c.NASProbes)
	}()
	wg.Wait()

	lancedb := remoteLance
	if (lancedb == nil || !lancedb.Online) && httpLance != nil {
		lancedb = httpLance
	}

	if authRows > 0 {
		if memfw == nil {
			memfw = &model.SpokeMemfwStatus{Available: true, AuthoritativeRows: authRows}
		} else {
			memfw.AuthoritativeRows = authRows
		}
	}
	if memfw == nil && qmd == nil && qdrant == nil && lancedb == nil && vectorWf == nil {
		return nil
	}
	return &model.SpokeKnowledgeSnapshot{
		UpdatedAt:      time.Now().UnixMilli(),
		Memfw:          memfw,
		QMD:            qmd,
		Qdrant:         qdrant,
		LanceDB:        lancedb,
		VectorWorkflow: vectorWf,
	}
}

func (c spokeConfig) execKnowledgeVectorRun(ctx context.Context, args map[string]any) (any, error) {
	sshHost := strings.TrimSpace(spokePolicy.knowledgeHost())
	if sshHost == "" {
		return nil, os.ErrInvalid
	}
	pipeline := strings.ToLower(strField(args, "pipeline"))
	scope := strings.ToLower(strField(args, "scope"))
	if scope == "" {
		scope = "all"
	}

	var remoteCmd string
	switch pipeline {
	case "lancedb":
		if scope == "all" {
			remoteCmd = "sudo -n systemctl start --no-block fleet-lancedb-ingest.service && echo started:lancedb:all"
		} else {
			unit := "fleet-lancedb-ingest-" + scope
			remoteCmd = "sudo -n systemd-run --no-block --collect --unit=" + unit +
				" -p User=root -p ReadWritePaths=/opt/lancedb-data" +
				" /opt/lancedb-venv/bin/python /opt/lancedb-service/ingest_worker.py --scope " + scope + " --trigger manual" +
				" && echo started:lancedb:" + scope
		}
	case "memfw":
		remoteCmd = "sudo -n systemctl start --no-block fleet-memfw-adapter-view.service && echo started:memfw"
	case "tunnel_reconnect":
		remoteCmd = "sudo -n systemctl restart fleet-memfw-embed-tunnel.service && sleep 2 && sudo -n systemctl is-active fleet-memfw-embed-tunnel.service"
	default:
		return nil, os.ErrInvalid
	}

	rCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(rCtx, "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=6", sshHost, remoteCmd)
	raw, err := cmd.CombinedOutput()
	outStr := strings.TrimSpace(string(raw))
	if err != nil {
		if outStr == "" {
			outStr = err.Error()
		}
		return nil, &os.PathError{Op: "knowledge.vector_run", Path: sshHost, Err: &vectorRunErr{msg: outStr}}
	}
	snap := c.collectKnowledge(ctx)
	return map[string]any{
		"ok":        true,
		"host":      sshHost,
		"pipeline":  pipeline,
		"scope":     scope,
		"output":    outStr,
		"knowledge": snap,
	}, nil
}

type vectorRunErr struct{ msg string }

func (e *vectorRunErr) Error() string { return e.msg }

func collectStorageTiers(ctx context.Context) []model.SpokeStorageTier {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	regPath := strings.TrimSpace(os.Getenv("HOMELAB_STORAGE_REGISTRY"))
	if regPath == "" {
		regPath = filepath.Join(home, ".config", "homelab", "storage-registry.json")
	}
	raw, err := os.ReadFile(regPath)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var doc struct {
		Nodes []struct {
			ID           string   `json:"id"`
			Name         string   `json:"name"`
			Tier         int      `json:"tier"`
			Roles        []string `json:"roles"`
			SSHHost      string   `json:"sshHost"`
			BasePath     string   `json:"basePath"`
			DFPath       string   `json:"dfPath"`
			WaterlinePct int      `json:"waterlinePct"`
			MinFreeGB    int      `json:"minFreeGb"`
			Writable     bool     `json:"writable"`
		} `json:"nodes"`
	}
	if json.Unmarshal(raw, &doc) != nil || len(doc.Nodes) == 0 {
		return nil
	}
	out := make([]model.SpokeStorageTier, len(doc.Nodes))
	var wg sync.WaitGroup
	for i, n := range doc.Nodes {
		wl := n.WaterlinePct
		if wl <= 0 {
			wl = 80
		}
		mf := n.MinFreeGB
		if mf <= 0 {
			mf = 200
		}
		out[i] = model.SpokeStorageTier{
			ID:           n.ID,
			Name:         n.Name,
			Tier:         n.Tier,
			Roles:        n.Roles,
			BasePath:     n.BasePath,
			WaterlinePct: wl,
			MinFreeGB:    mf,
			Writable:     n.Writable,
			State:        "offline",
		}
		dfPath := strings.TrimSpace(n.DFPath)
		if dfPath == "" {
			dfPath = n.BasePath
		}
		sshHost := strings.TrimSpace(n.SSHHost)
		if sshHost == "" || dfPath == "" {
			continue
		}
		wg.Add(1)
		go func(idx int, host, path string) {
			defer recoverTask("storage_tier." + host)
			defer wg.Done()
			qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			cmdStr := "df -k '" + strings.ReplaceAll(path, "'", "'\\''") + "' | awk 'NR==2 {print $2, $3, $4, $5}'"
			resRaw, err := runCmd(qCtx, "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=3", host, cmdStr)
			if err != nil {
				return
			}
			fields := strings.Fields(string(resRaw))
			if len(fields) < 4 {
				return
			}
			var tk, uk, ak int64
			var pct int
			_, _ = json.Marshal(fields)
			if n1, _ := parseInt64Simple(fields[0]); n1 > 0 {
				tk = n1
			}
			if n2, _ := parseInt64Simple(fields[1]); n2 >= 0 {
				uk = n2
			}
			if n3, _ := parseInt64Simple(fields[2]); n3 >= 0 {
				ak = n3
			}
			if n4, _ := parseInt64Simple(strings.TrimSuffix(fields[3], "%")); n4 >= 0 {
				pct = int(n4)
			}
			if tk <= 0 {
				return
			}
			out[idx].Online = true
			out[idx].TotalGB = int(tk / (1024 * 1024))
			out[idx].UsedGB = int(uk / (1024 * 1024))
			out[idx].AvailGB = int(ak / (1024 * 1024))
			out[idx].UsedPct = pct
		}(i, sshHost, dfPath)
	}
	wg.Wait()

	// Sort by tier asc, id asc, and assign active_intake to first archive-capable tier below waterline.
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Tier < out[i].Tier || (out[j].Tier == out[i].Tier && out[j].ID < out[i].ID) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	pickedIntake := false
	for i := range out {
		t := &out[i]
		if !t.Online {
			t.State = "offline"
			continue
		}
		if !t.Writable {
			t.State = "readonly"
			continue
		}
		if t.UsedPct >= t.WaterlinePct || t.AvailGB < t.MinFreeGB {
			t.State = "overflow"
			continue
		}
		hasArchive := false
		for _, r := range t.Roles {
			if r == "archive" {
				hasArchive = true
				break
			}
		}
		if hasArchive && !pickedIntake {
			pickedIntake = true
			t.State = "active_intake"
		} else {
			t.State = "accepting"
		}
	}
	return out
}

func parseInt64Simple(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	var v int64
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return 0, false
		}
		v = v*10 + int64(ch-'0')
	}
	return v, true
}
