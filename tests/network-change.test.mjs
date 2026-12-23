import test from "node:test";
import assert from "node:assert/strict";
import { networkChange } from "../src/engine/networkChange.ts";
import { saveLiveSqm } from "../src/engine/liveAdapter.ts";

const id = "f".repeat(32);
for (const decision of ["confirm", "undo", "cancel", "expired", "bad id", "non-pending"]) {
  test("configuration confirmation / " + decision, async (t) => {
    let tick, dialog, calls = [], closed = false;
    const old = {document:global.document,window:global.window};
    t.after(()=>{Object.assign(global, old)});
    global.window = { setInterval(fn) { tick=fn; return 0; } };
    global.document = {
      createElement(){return {setAttribute(){}, append(...children){this.children=children}, showModal(){}, close(){}, remove(){closed=true}}},
      body:{append(d){dialog=d}}
    };
    t.mock.method(global,"fetch", async (path,opts)=>{
      calls.push([path,opts.body]);
      if (decision==="non-pending") return Response.json({ok:true});
      if (path.endsWith("/recovery")) {
        const {action}=JSON.parse(opts.body);
        return Response.json({ok:action==="confirm",rolledBack:action==="undo"});
      }
      return Response.json({pending:{name:"sqm", id:decision==="bad id"?"":id, remaining:24}}, {status:202});
    });
    if (decision==="bad id") {
      await assert.rejects(networkChange("/test",{}),/无法校验/);
      assert.equal(calls.length,1);return;
    }
    const result=saveLiveSqm(true,13000,7000);
    await new Promise(resolve=>setImmediate(resolve));
    if (decision==="non-pending") { assert.equal(await result,true); assert.equal(dialog,undefined); return; }
    assert.equal(dialog.children[2].autofocus,true);
    if (decision==="expired") {
      const now=Date.now();
      t.mock.method(Date,"now",()=>now+31000);tick();
      assert.equal(await result,false);
      assert.equal(calls.length,1);
    } else {
      if (decision==="cancel") dialog.oncancel({preventDefault(){}});
      else dialog.children[decision==="confirm"?3:2].onclick();
      const action = decision==="confirm"?"confirm":"undo";
      assert.equal(await result,action==="confirm"?true:"restored");
      assert.deepEqual(calls[1],["/api/v1/recovery",JSON.stringify({action,id})]);
    }
    assert.equal(closed,true);
  });
}
