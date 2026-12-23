import test from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { chmodSync, existsSync, mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync, linkSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { spawnSync } from "node:child_process";

// Exercise the actual switch/rollback shell with isolated files and fake
// procfs and telemetry. No SSH, real init scripts or network access.
const source = readFileSync(new URL("../deploy/deploy-from-mac.sh", import.meta.url), "utf8");
const script = source.split("<<'REMOTE'\n")[1].split("\nREMOTE\n")[0]
  .replaceAll("/mnt/nvme-docker/apps/hl-home", "$QA/app")
  .replaceAll("/usr/local/bin/", "$QA/bin/")
  .replaceAll("/proc/", "$QA/proc/")
  .replaceAll("/etc/init.d/homelab-guardian", "$QA/bin/init")
  .replaceAll("/etc/homelab-safeops/", "$QA/")
  .replaceAll("/lib/upgrade/keep.d/", "$QA/")
  .replaceAll("/var/run/homelab-guardian/", "$QA/")
  .replaceAll("/sys/fs/cgroup/homelab-guardian", "$QA/guard")
  .replaceAll("/etc/init.d/homelab-agent", "serviceDouble")
  .replaceAll("/sys/fs/cgroup/homelab-agent", "$QA/budget");

// The limits come from the agent itself, so the script cannot drift away from them.
const budgetSource = readFileSync(new URL("../agent/router_budget.go", import.meta.url), "utf8");
const goBudget = key => budgetSource.match(new RegExp(`\\{"${key.replaceAll(".", "\\.")}", "([^"]+)"\\}`))[1];

// The new build is a small program, because the script asks it for a session.
const newAgent = `#!/bin/sh
[ "$1" = --session-token ] && [ -s "$2" ] || exit 1
echo fixture-token`;

for (const scenario of ["ok", "no-auth", "custom-port", "first-install", "bad-port", "first-install-failed", "partial-failed", "partial-update", "stop-failed", "pending", "precutover", "no-rescue", "guard-stalled", "guard-failed", "stalled", "unlimited", "wrong-version"]) {
  test("gateway release gate, " + scenario, t => {
    const dir = mkdtempSync(join(tmpdir(), "hl-switch-"));
    t.after(() => rmSync(dir, { force:true, recursive:true }));
    const put = (name,value) => writeFileSync(join(dir,name), value);
    const get = name => readFileSync(join(dir,name),"utf8");
    const stage = ".release.fixture";
    for (const path of ["app/dist","bin","proc/42","proc/43","guard","budget","app/"+stage+"/dist","app/"+stage+"/deploy/bin"]) {
      mkdirSync(join(dir,path),{recursive:true});
    }
    const first = scenario.startsWith("first-install");
    const partial = scenario.startsWith("partial");
    if (first || partial || scenario==="stop-failed") {
      rmSync(join(dir,"app/dist"),{recursive:true});
      if (partial) { put("bin/homelab-agent","old-agent"); chmodSync(join(dir,"bin/homelab-agent"),0o755); }
    }
    else {
      put("app/dist/index.html","old-ui");
      put("app/dist/floorplan-layout.json","owner-plan");
      put("app/homelab-agent","old-agent");
      for (const path of ["bin/homelab-agent","bin/homelab-guard","bin/init"]) {
        put(path, path==="bin/init" ? "#!/bin/sh\nexit 0\n" : "old-agent");
        chmodSync(join(dir,path),0o755);
      }
    }
    put("app/"+stage+"/dist/index.html","new-ui");
    put("app/"+stage+"/deploy/bin/homelab-agent-linux-amd64",newAgent);
    put("app/site.json",JSON.stringify({ gatewayIp:"192.0.2.1" }));
    if (scenario!=="no-auth") put("app/auth.json","{}");
    put("app/"+stage+"/deploy/homelab-guardian.init","#!/bin/sh\nexit 0\n");
    put("proc/43/cgroup","0::/homelab-guardian\n");
    put("proc/43/oom_score_adj","-900");
    put("guard/cpu.max","5000 20000");
    put("guard/memory.max",scenario==="guard-failed"?"max":"33554432");
    put("guard/pids.max","32");
    put("alive","100 ok");
    put("proc/43/exe",newAgent);
    put("proc/42/cgroup","0::/homelab-agent\n");
    linkSync(join(dir,"app/"+stage+"/deploy/bin/homelab-agent-linux-amd64"), join(dir,"proc/42/exe"));
    const limits={"cpu.max":goBudget("cpu.max"),"cpu.weight":goBudget("cpu.weight"),"memory.max":scenario==="unlimited"||["first-install-failed","partial-failed","stop-failed"].includes(scenario)?"max":goBudget("memory.max"),"memory.high":goBudget("memory.high"),"memory.oom.group":goBudget("memory.oom.group"),"pids.max":goBudget("pids.max")};
    for (const [key,value] of Object.entries(limits)) put("budget/"+key,value);
    const mock = `
      chown(){ :; }
      flock(){ [ "$1" = -n ] && [ "$2" = 9 ] && echo locked >&9; }
      serviceDouble(){ echo "$1" >> "$QA/service"; case "$1" in stop) [ "$CASE" != stop-failed ] || return 1; touch "$QA/stopped"; return 0;; restart) rm -f "$QA/stopped";; *) return 0;; esac; cat "$QA/bin/homelab-agent" >> "$QA/starts"; echo >> "$QA/starts"; }
      pidof(){ if [ "$1" = homelab-guard ]; then echo 43; elif [ ! -f "$QA/stopped" ]; then echo 42; else return 1; fi; }
      seq(){ echo 1; }
      sleep(){ touch "$QA/advanced"; if [ "$CASE" != guard-stalled ]; then echo "200 ok" > "$QA/alive"; fi; }
      curl(){
        case "$*" in
          */telemetry*|*/recovery*)
            for arg do case "$arg" in @*) header=\${arg#@};; esac; done
            [ "$(cat "$header")" = "Cookie: hl_session=fixture-token" ] || return 22
            echo sample;;
          *https://192.0.2.1:*)
            [ "$CASE" != custom-port ] || case "$*" in *:5443/*) ;; *) return 7;; esac
            [ "$CASE" = custom-port ] || case "$*" in *:4443/*) ;; *) return 7;; esac
            if [ "$CASE" = no-rescue ] || [ "$CASE" = precutover ]; then echo 000; else echo 403; fi;;
          *) echo sample;;
        esac
      }
      jsonfilter(){
        cat >/dev/null
        if [ "$2" = "@.gatewayIp" ]; then echo 192.0.2.1
        elif [ "$2" = "@.rescuePort" ]; then case "$CASE" in custom-port) echo 5443;; bad-port) echo 65536;; *) return 1;; esac
        elif [ "$2" = "@.pending" ]; then if [ "$CASE" = pending ]; then touch "$QA/pending.json"; echo true; else echo false; fi
        elif [ "$2" = "@.version" ]; then
          if [ "$CASE" = wrong-version ]; then echo 4.0.3; else echo 5.0.0; fi
        elif [ -f "$QA/advanced" ]; then
          echo 9000
          if [ "$CASE" = stalled ]; then echo 4000; else echo 8000; fi
        else echo 5000; echo 4000; fi
      }
      sha256sum(){ shasum -a 256 "$@"; }
    `;
    const hash = createHash("sha256").update(newAgent).digest("hex");
    const res = spawnSync("/bin/sh",["-se","--",stage,hash,"5.0.0",["precutover","partial-failed","stop-failed"].includes(scenario)||first?"precutover":"routine"], {
      cwd:dir,env:{QA:dir,CASE:scenario,PATH:process.env.PATH},input:mock+script+"\n",encoding:"utf8",timeout:8000
    });
    const ok = ["ok","precutover","custom-port","bad-port","first-install"].includes(scenario);
    assert.equal(get("transaction.lock"),"locked\n");
    const guardGone = ["first-install-failed","partial-failed","partial-update"].includes(scenario);
    assert.equal(existsSync(join(dir,"bin/homelab-guard")),!guardGone);
    if (!guardGone) assert.equal(get("bin/homelab-guard"),["pending","stop-failed"].includes(scenario)||ok ? newAgent : "old-agent");
    assert.equal(existsSync(join(dir,"homelab-guardian")),ok);
    if(ok) assert.match(get("homelab-guardian"),/homelab-guard\n.*init\n.*S94homelab-guardian/);
    assert.equal(res.status,ok ? 0 : 1,res.stderr);
    // Autostart belongs to a verified version only, and every verified one gets it.
    const service = existsSync(join(dir,"service")) ? get("service") : "";
    assert.equal(service, ok ? "restart\nenable\n" : service.replace(/^enable\n/gm,""));
    if (scenario==="no-auth") {
      // Refused before the switch, so the running version was never touched.
      assert.equal(existsSync(join(dir,"starts")),false);
      assert.equal(get("bin/homelab-agent"),"old-agent");
      assert.equal(get("app/dist/index.html"),"old-ui");
      return;
    }
    if (scenario==="partial-update") {
      assert.match(res.stderr,/--init/);
      assert.equal(existsSync(join(dir,"starts")),false);
      assert.equal(get("bin/homelab-agent"),"old-agent");
      return;
    }
    if (scenario==="stop-failed") {
      // It may still be running, so it keeps its guardian.
      assert.equal(res.status,1);
      assert.match(res.stderr,/did not stop/);
      for (const path of ["bin/homelab-agent","bin/homelab-guard"]) assert.equal(existsSync(join(dir,path)),true,path);
      return;
    }
    if (scenario==="first-install-failed" || scenario==="partial-failed") {
      // Nothing to restore: the unverified agent must be gone, not running unguarded.
      assert.equal(res.status,1);
      assert.match(get("service"),/restart\ndisable\nstop\n$/);
      for (const path of ["bin/homelab-agent","bin/homelab-guard","app/homelab-agent","app/dist"]) assert.equal(existsSync(join(dir,path)),false,path);
      return;
    }
    assert.equal(existsSync(join(dir,"app/"+stage+"/session")),false,"the session file must not outlive the check");
    assert.equal(get("starts"),ok ? newAgent+"\n" : scenario==="guard-failed" ? "old-agent\n" : newAgent+"\nold-agent\n");
    for (const path of ["bin/homelab-agent","app/homelab-agent"]) assert.equal(get(path),ok ? newAgent:"old-agent");
    assert.equal(get("app/dist/index.html"),ok ? "new-ui":"old-ui");
    if(!first) assert.equal(get("app/dist/floorplan-layout.json"),"owner-plan","the owner's floor plan survives an update");
    if(ok && !first) {
      assert.equal(get("app/"+stage+"/old-dist/index.html"),"old-ui");
      assert.equal(get("app/"+stage+"/previous"),"old-agent");
    }
  });
}

test("installation does not enable the agent before it is verified", () => {
  const initialize = source.slice(source.indexOf("initialize_gateway() {"), source.indexOf("deploy_gateway() {"));
  assert.doesNotMatch(initialize, /homelab-agent (enable|start|restart)/);
});

test("installation names what the gateway lacks before touching it", () => {
  const path = new URL("../deploy/deploy-from-mac.sh", import.meta.url).pathname;
  const run = (arch, missing) => spawnSync("/bin/bash", ["-c", `source "$1" gateway.example --init
    ssh(){ shift; uname(){ echo ${arch}; }; command(){ [ "$2" != "${missing}" ]; }; eval "$*"; }
    initialize_gateway`, "check", path], { env:{ PATH:"/usr/bin:/bin" }, encoding:"utf8", timeout:5000 });
  for (const [arch, missing, message] of [["aarch64","",/x86-64, the gateway is aarch64/],["x86_64","curl",/Install curl on the gateway first/],["x86_64","",/Mount your data disk/]]) {
    const res = run(arch, missing);
    assert.notEqual(res.status, 0);
    assert.match(res.stderr, message);
  }
});

test("deployment needs an explicit host and a safe directory", () => {
  const path = new URL("../deploy/deploy-from-mac.sh", import.meta.url).pathname;
  const check = (args, env={}) => spawnSync("/bin/bash", ["-c", 'script=$1; shift; source "$script" "$@"; check_arguments', "check", path, ...args],
    // Minimal PATH: if the script ever ran past the check, it would stop at the missing pnpm.
    { env:{ PATH:"/usr/bin:/bin", ...env }, encoding:"utf8", timeout:5000 }).status;
  assert.equal(check(["gateway.example"]), 0);
  assert.equal(check([]), 2);
  assert.equal(check(["-oProxyCommand=x"]), 2);
  assert.equal(check(["gateway.example"], { HL_APP_DIR:"/mnt/data/apps/a", HL_DATA_MOUNT:"/mnt/data" }), 0);
  assert.equal(check(["gateway.example"], { HL_APP_DIR:"/mnt/data/../../overlay/a", HL_DATA_MOUNT:"/mnt/data" }), 2);
  assert.equal(check(["gateway.example"], { HL_APP_DIR:"/overlay/a", HL_DATA_MOUNT:"/mnt/data" }), 2);
  assert.equal(check(["gateway.example"], { HL_APP_DIR:"/mnt/data/a'; reboot", HL_DATA_MOUNT:"/mnt/data" }), 2);
});
