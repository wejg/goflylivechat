const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const script = fs.readFileSync(__dirname+'/../static/js/agent-session.js','utf8');

function session(){
    let token='initial', now=100000;
    const events={}, requests=[];
    const window={addEventListener:(key,fn)=>events[key]=fn,dispatchEvent(){}};
    window.top=window;
    const document={hidden:false,addEventListener:window.addEventListener};
    const localStorage={getItem:()=>token,setItem:(_,value)=>token=value,removeItem:()=>token=null};
    vm.runInNewContext(script,{window,document,localStorage,Event:class{},Date:{now:()=>now},
        $:{ajax(req){requests.push(req);return {abort(){req.complete();}};}}});
    return {document,events,requests,localStorage,advance(){now+=60001;}};
}

test('trusted activity refreshes once per minute, with no background or synthetic renewals',()=>{
    const s=session();
    s.events.DOMContentLoaded();
    s.events.keydown({isTrusted:true});
    assert.equal(s.requests.length,1);
    const first=s.requests[0];
    first.success({code:200,result:{token:'renewed'}});
    first.complete();
    s.events.input({isTrusted:true});
    s.advance();
    s.events.wheel({isTrusted:false});
    s.document.hidden=true;
    s.events.pointerdown({isTrusted:true});
    assert.equal(s.requests.length,1);
    s.document.hidden=false;
    s.events.touchmove({isTrusted:true});
    assert.equal(s.requests[1].headers.token,'renewed');
});

test('late renewal cannot restore a logged-out session or overwrite a different login',()=>{
    for(const next of [null,'other']){
        const s=session();
        s.events.DOMContentLoaded();
        s.events['agent-logout']();
        s.localStorage.setItem('token',next);
        s.requests[0].success({code:200,result:{token:'stale'}});
        assert.equal(s.localStorage.getItem('token'),next);
    }
});
