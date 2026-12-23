import test from 'node:test';
import assert from 'node:assert/strict';
import { mainPath, subscriptionOrder, defaultExpanded, rateWindow, rateLabel, observedHours, mergeRates, rateStroke, delayButton } from '../src/engine/monitor.ts';
import { setProxyView, nodeProvider, isHiddenGroup } from '../src/engine/siteHints.ts';

test('GLOBAL preserves subscription order, deduplicates, retains extra groups', () => {
  const p = {TW:{}, GLOBAL:{all:['leaf','🚀 Proxy','🇺🇸 US-Own','leaf','missing','TW']}, leaf:{}, '🇺🇸 US-Own':{}, '🚀 Proxy':{}, Other:{}};
  assert.deepEqual(subscriptionOrder(p), ['leaf','🚀 Proxy','🇺🇸 US-Own','TW','Other']);
  assert.deepEqual(subscriptionOrder({B:{},A:{}}), ['B','A']);
  setProxyView({expandedGroups:['US-Own']});
  assert.deepEqual(['🚀 Proxy','🇺🇸 US-Own','SG','US-Auto'].map(name=>defaultExpanded({name})),[true,true,false,false]);
});
test('site proxy view is applied and cleared', () => {
  setProxyView({hiddenGroups:['Exit A'],nodeProviders:{A1:'Example Cloud','':'x'}});
  assert.equal(isHiddenGroup('🌐 exit a'),true);
  assert.equal(nodeProvider('🌐 A1 Reality'),'Example Cloud');
  assert.equal(nodeProvider('🌐 A12 Reality'),null);
  setProxyView(undefined);
  assert.deepEqual([isHiddenGroup('Exit A'),nodeProvider('A1'),defaultExpanded({name:'US-Own'}),defaultExpanded({name:'🚀 Proxy'})],[false,null,false,true]);
});
test('main exit follows mode, nested selections and cycles', () => {
  const groups = new Map([['GLOBAL','DIRECT'],['🚀 Proxy','America'],['America','US-Own'],['US-Own','US2 Reality']]);
  assert.deepEqual(mainPath('rule',groups), ['🚀 Proxy','America','US-Own','US2 Reality']);
  assert.deepEqual(mainPath('global',groups), ['GLOBAL','DIRECT']);
  assert.deepEqual(mainPath('direct',groups), ['DIRECT']);
  groups.set('US-Own','America');
  assert.equal(mainPath('rule',groups).at(-1),'循环引用');
});
test('window distinguishes idle, stale and unavailable, with independent peaks', () => {
  const pts = [{at:1000,up:10000,down:0},{at:120000,up:200,down:400},{at:122000,up:50,down:800},{at:124000,up:0,down:0}];
  const r = rateWindow(pts,124000,180);
  assert.deepEqual([r.up,r.down,r.latest.up,r.latest.down],[200,800,0,0]);
  assert.deepEqual([r.upAt, r.downAt], [120000, 122000]);
  assert.equal(rateWindow([],124000,180).upAt, undefined);
  assert.equal(rateWindow(pts,131000,180).latest, undefined);
  assert.equal(rateLabel(1024**2),'1.00 MB/s');
  assert.equal(rateLabel(127),'127 B/s');
  assert.equal(observedHours(124000,[]).every(h=>h.status==='unknown'),true);
});
test('2px columns with 1px gaps keep the newest real sample and compute only visible peaks', () => {
  const samples = Array.from({length:1200}, (_,i) => ({at: 2000*i+100+(i%7), up:1200-i, down:i}));
  const now = samples.at(-1).at;
  assert.equal(rateStroke,2);
  for (const width of [259,328,329,600,811,884,1365,3200,3600]) {
    const r = rateWindow(samples,now,width);
    assert.equal(r.points.length,Math.floor((width+1)/3));
    assert.equal(r.points.at(-1).x,width-1);
    assert.equal(r.latest.at,now);
    assert.equal(r.up, r.points.length);
    assert.ok(r.points.slice(1).every((p,i)=>p.x-r.points[i].x-rateStroke === 1));
    assert.equal(r.upAt, samples.at(-r.points.length).at);
  }
  const gap=rateWindow([samples.at(-3),samples.at(-1)],now,600);
  assert.deepEqual(gap.points.map(p=>p.x),[593,599]);
});
test('normal telemetry tails extend a long series once, clear on reset and cap the window', () => {
  const series = Array.from({length:1202},(_,i)=>({at:i*2000,up:2,down:3}));
  const first = series.slice(0,1200);
  const recent = series.slice(-60);
  const merged = mergeRates(first, recent);
  assert.deepEqual(merged,series.slice(2));
  assert.deepEqual(mergeRates(merged,recent),merged);
  assert.deepEqual(mergeRates(merged,[]),[]);
  assert.deepEqual(mergeRates(merged,[{at:3000000,up:0,down:0}]),[{at:3000000,up:0,down:0}]);
});
test('group, global and error feedback stay scoped to the requested delay test', () => {
  const self = {group:'🇺🇸 US-Own',status:'running'};
  const scopes = [undefined,'🚀 Proxy','🇺🇸 US-Own','Apple'];
  assert.deepEqual(scopes.map(g=>delayButton(self,g).testing), [false,false,true,false]);
  assert.deepEqual(scopes.map(g=>delayButton({status:'running'},g).testing), [true,false,false,false]);
  assert.deepEqual(scopes.map(g=>delayButton({...self,status:'failed'},g).failureLabel), [undefined,undefined,'测速失败',undefined]);
  assert.equal(delayButton({status:'partial'}).failureLabel,'部分失败');
  assert.ok(scopes.every(g=>!delayButton(null,g).disabled));
});
test('a later failed WAN probe is visible even after a successful probe', () => {
  const slots = observedHours(124000,[{hour:0,samples:2,online:1,maxLatency:4}]);
  assert.equal(slots.at(-1).status,'minor');
  assert.equal(slots.at(-2).status,'unknown');
  const fullDown = observedHours(124000,[{hour:0,samples:2,online:0,maxLatency:0}]);
  assert.equal(fullDown.at(-1).status,'outage');
});
test('24h health slots grade single redial as minor even in partial hours, moderate drops as degraded, and >=6 offline probes as outage', () => {
  const at = 25 * 3600000;
  const slots = observedHours(at, [
    { hour: 20, samples: 240, online: 240, maxLatency: 18 },   // healthy
    { hour: 21, samples: 10,  online: 9,   maxLatency: 19 },   // partial-hour 1 redial -> minor (not outage!)
    { hour: 22, samples: 240, online: 239, maxLatency: 19.5 }, // full-hour 1/240 redial -> minor
    { hour: 23, samples: 240, online: 238, maxLatency: 72 },   // transient + high latency -> degraded
    { hour: 24, samples: 240, online: 236, maxLatency: 15 },   // 4/240 drops -> degraded
    { hour: 25, samples: 240, online: 220, maxLatency: 20 },   // 20/240 (~5 min) -> outage
  ]);
  assert.equal(slots[18].status, 'healthy');
  assert.equal(slots[19].status, 'minor');
  assert.equal(slots[20].status, 'minor');
  assert.equal(slots[20].offlineSamples, 1);
  assert.equal(slots[20].samples, 240);
  assert.equal(slots[21].status, 'degraded');
  assert.equal(slots[22].status, 'degraded');
  assert.equal(slots[23].status, 'outage');
});

import { createLiveBaseSnapshot, mergeLiveTelemetry } from '../src/engine/liveAdapter.ts';
test('full and compact telemetry show the same exit, distinct WAN/core samples and no fake node when offline', () => {
  const selections={'🚀 Proxy':'America',America:'US-Own','US-Own':'US2'};
  const proxies={TW:{type:'Selector',all:['DIRECT'],now:'DIRECT'}, 'Probe-US1-Reality':{type:'Selector',all:['US2'],now:'US2',hidden:true}, HiddenGroup:{type:'Fallback',all:['US2'],now:'US2',hidden:true}, GLOBAL:{all:['US2','🚀 Proxy','US-Own','America','TW','Probe-US1-Reality','HiddenGroup']},
    ...Object.fromEntries(Object.entries(selections).map(([k,now])=>[k,{now,all:[now],type:k==='US-Own'?'Fallback':'Selector'}])),
    US2:{type:'Vless',history:[{delay:130}]}};
  const live = {timestamp:125000, system:{wanOnline:true},ports:[], clients:[], docker:[],disks:[],wanRates:[{at:124000,up:100,down:300}],
    mihomo:{online:true,version:'v1',mode:'rule',proxies,rates:[{at:124500,up:75,down:195}]}};
  const full=mergeLiveTelemetry(createLiveBaseSnapshot(),live,true);
  assert.deepEqual(full.proxyGroups.map(g=>g.name),['🚀 Proxy','US-Own','America','TW']);
  assert.equal(full.proxyGroups[1].mode,'fallback');
  assert.equal(full.wanRates[0].up,100);
  assert.equal(full.mihomo.rates[0].down,195);
  const compact=mergeLiveTelemetry(full,{...live,compact:true,mihomo:{...live.mihomo,proxies:undefined,selections}});
  assert.deepEqual(compact.mihomo.path, ['🚀 Proxy','America','US-Own','US2']);
  assert.deepEqual(full.mihomo.path, compact.mihomo.path);
  const off=mergeLiveTelemetry(compact,{...live,compact:true,mihomo:{online:false}});
  assert.deepEqual(off.mihomo.path,[]);
  assert.equal(off.proxyGroups.length,0);
});

test('proxy-only tails merge independently and never fall back to kernel rates', () => {
  const source = {timestamp:6000,system:{wanOnline:true},ports:[],clients:[],traffic24h:{total:4000,proxy:1200},
    mihomo:{online:true, mode:'rule', rates:[{at:6000,up:500,down:800}]}};
  const legacy = mergeLiveTelemetry(createLiveBaseSnapshot(),source,true);
  assert.deepEqual(legacy.mihomo.proxyRates,[]);
  assert.deepEqual(legacy.traffic24h,source.traffic24h);
  const samples = [2000,4000,6000].map(at=>({at,up:at/100,down:at/10}));
  const full = mergeLiveTelemetry(legacy,{...source,mihomo:{...source.mihomo, proxyRatePending:true, proxyRates:samples.slice(0,2)}});
  const compact = mergeLiveTelemetry(full,{...source,compact:true,mihomo:{...source.mihomo,proxyRates:samples.slice(1)}});
  assert.equal(full.mihomo.proxyRatePending, true);
  assert.equal(compact.mihomo.proxyRatePending, undefined);
  assert.deepEqual(compact.mihomo.proxyRates,samples);
  assert.deepEqual(mergeLiveTelemetry(compact,{...source,mihomo:{online:false}}).mihomo.proxyRates,[]);
  assert.deepEqual(mergeLiveTelemetry(compact,source).mihomo.proxyRates,[]);
});

import { canCloseFlow } from '../src/engine/liveAdapter.ts';
test('gateway flows survive offline compact updates and cannot be closed', () => {
  const f={id:'gw:x', source:'gateway', network:'TCP',rule:'GatewayDirect',sourceIp:'192.0.2.10',egress:'DIRECT',downloadMb:1,uploadMb:2};
  const s=mergeLiveTelemetry(createLiveBaseSnapshot(),{compact:true,timestamp:125000,system:{conntrackCount:99},ports:[],clients:[],docker:[],disks:[],mihomo:{online:false,connections:1,directRateMbps:4,flows:[f]}});
  assert.equal(s.mihomo.activeConnections,1);
  assert.equal(s.mihomo.directRateMbps,4);
  assert.equal(s.flows[0].source,'gateway');
  assert.deepEqual([s.flows[0],{id:'gw:legacy'},{id:'a',controllable:false},{id:'b',source:'gateway'},{id:'c'}].filter(canCloseFlow),[{id:'c'}]);
});

test('wanOnline requires strict boolean true and flow rate avoids bogus spikes after missing bytes', () => {
  const s1 = mergeLiveTelemetry(createLiveBaseSnapshot(), {
    timestamp: 10_000,
    system: { wanOnline: /** @type {any} */ ("false"), wanIp: "203.0.113.10" },
    ports: [],
    clients: [],
    docker: [],
    disks: [],
    mihomo: {
      online: true,
      flows: [{ id: "f1", sourceIp: "192.0.2.5", host: "example.com", port: 443, network: "TCP", egress: "PROXY", isProxy: true, downloadMb: 10, uploadMb: 2 }],
    },
  }, true);
  assert.equal(s1.wanOnline, false, 'string "false" must never evaluate as online');
  assert.equal(s1.router.wanIp, "203.0.113.10", "a line that is down keeps showing the address it holds");
  assert.equal(mergeLiveTelemetry(s1, { system: { wanOnline: true, wanLatencyMs: 5.2, wanHopMs: 3.2 }, ports: [], clients: [], docker: [], disks: [] }).router.carrierHopMs, 3.2);

  // Sample 2 has missing/non-finite bytes -> must output 0 and NOT poison baseline with 0
  const s2 = mergeLiveTelemetry(s1, {
    timestamp: 12_000,
    system: { wanOnline: true },
    ports: [],
    clients: [],
    docker: [],
    disks: [],
    mihomo: {
      online: true,
      flows: [{ id: "f1", sourceIp: "192.0.2.5", host: "example.com", port: 443, network: "TCP", egress: "PROXY", isProxy: true, downloadMb: Number.NaN, uploadMb: undefined }],
    },
  });
  assert.equal(s2.flows[0].rateMbps, 0);

  // Sample 3 resumes valid bytes (14 MiB) -> must NOT spike as (14 - 0) / 2s
  const s3 = mergeLiveTelemetry(s2, {
    timestamp: 14_000,
    system: { wanOnline: true },
    ports: [],
    clients: [],
    docker: [],
    disks: [],
    mihomo: {
      online: true,
      flows: [{ id: "f1", sourceIp: "192.0.2.5", host: "example.com", port: 443, network: "TCP", egress: "PROXY", isProxy: true, downloadMb: 12, uploadMb: 2 }],
    },
  });
  assert.equal(s3.flows[0].rateMbps, 0, "First valid reading after missing bytes must establish baseline without spike");

  // Sample 4 is second consecutive valid reading (15 MiB, +1 MiB in 2s -> ~4.19 Mbps)
  const s4 = mergeLiveTelemetry(s3, {
    timestamp: 16_000,
    system: { wanOnline: true },
    ports: [],
    clients: [],
    docker: [],
    disks: [],
    mihomo: {
      online: true,
      flows: [{ id: "f1", sourceIp: "192.0.2.5", host: "example.com", port: 443, network: "TCP", egress: "PROXY", isProxy: true, downloadMb: 13, uploadMb: 2 }],
    },
  });
  assert.ok(s4.flows[0].rateMbps > 4 && s4.flows[0].rateMbps < 4.5, `Expected ~4.19 Mbps, got ${s4.flows[0].rateMbps}`);
});
