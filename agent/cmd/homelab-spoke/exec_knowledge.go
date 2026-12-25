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

func collectLocalMemfw(ctx context.Context) *model.SpokeMemfwStatus {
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
	mCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	raw, err := runCmd(mCtx, bin, "status", "-r", vaultDir, "--json", "--full")
	if err != nil {
		return &model.SpokeMemfwStatus{Available: false, Error: err.Error()}
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return &model.SpokeMemfwStatus{Available: false, Error: "invalid memfw status JSON"}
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

func collectRemoteKnowledgeNAS(ctx context.Context, sshHost string) (*model.SpokeQMDStatus, *model.SpokeQdrantStatus, *model.SpokeLanceDBStatus, int) {
	sshHost = strings.TrimSpace(sshHost)
	if sshHost == "" {
		return nil, nil, nil, 0
	}
	rCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	pyScript := `import json,os,sqlite3,urllib.request
out={"qmd":None,"qdrant":None,"lancedb":None,"auth_rows":0}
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
		return &model.SpokeQMDStatus{Available: false, Error: msg}, nil, nil, 0
	}
	var doc struct {
		QMD      *model.SpokeQMDStatus     `json:"qmd"`
		Qdrant   *model.SpokeQdrantStatus  `json:"qdrant"`
		LanceDB  *model.SpokeLanceDBStatus `json:"lancedb"`
		AuthRows int                       `json:"auth_rows"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return &model.SpokeQMDStatus{Available: false, Error: "invalid remote knowledge JSON"}, nil, nil, 0
	}
	return doc.QMD, doc.Qdrant, doc.LanceDB, doc.AuthRows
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
		qmd, qdrant, remoteLance, authRows = collectRemoteKnowledgeNAS(ctx, spokePolicy.knowledgeHost())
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
	if memfw == nil && qmd == nil && qdrant == nil && lancedb == nil {
		return nil
	}
	return &model.SpokeKnowledgeSnapshot{
		UpdatedAt: time.Now().UnixMilli(),
		Memfw:     memfw,
		QMD:       qmd,
		Qdrant:    qdrant,
		LanceDB:   lancedb,
	}
}
