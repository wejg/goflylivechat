const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const script = fs.readFileSync(__dirname+'/../static/js/chat-socket.js','utf8');

function setup() {
    const sockets=[], timers=new Map();
    let next=0;
    class WebSocket {
        static CONNECTING=0;
        static OPEN=1;
        static CLOSED=3;
        constructor(url) { this.url=url; this.readyState=0; sockets.push(this); }
        open() { this.readyState=1; this.onopen?.({}); }
        close() { this.readyState=3; this.onclose?.({}); }
    }
    const chat=vm.runInNewContext(script+'; new ChatSocket("first")',{
        WebSocket,
        setTimeout(fn,ms){timers.set(++next,{fn,ms});return next;},
        clearTimeout(id){timers.delete(id);}
    });
    function runTimers(){
        for(const [key,entry] of [...timers]){
            timers.delete(key);
            entry.fn();
        }
    }
    return {chat,sockets,timers,runTimers};
}

test('explicit close during backoff cancels the old reconnect and ignores late events',()=>{
    const {chat,sockets,timers,runTimers}=setup();
    sockets[0].open();
    const stale=sockets[0].onmessage;
    sockets[0].close();
    const lateRetry=[...timers.values()][0].fn;
    chat.close();
    chat.onmessage=()=>assert.fail('obsolete connection delivered an event');
    stale({});
    lateRetry();
    runTimers();
    assert.equal(sockets.length,1);
    assert.equal(timers.size,0);
});

test('focus and scheduled retry share one connection and use the refreshed URL',()=>{
    const {chat,sockets,timers,runTimers}=setup();
    sockets[0].open();
    sockets[0].close();
    const staleRetry=[...timers.values()][0].fn;
    chat.url='renewed';
    chat.connect();
    chat.connect();
    sockets[1].open();
    staleRetry();
    assert.equal(sockets.length,2);
    assert.equal(sockets[1].url,'renewed');
    assert.equal(timers.size,1);
    chat.close();
    assert.equal(timers.size,0);
});

test('handshake timeout retries once, permanent session failure stops all timers',()=>{
    const {chat,sockets,timers,runTimers}=setup();
    runTimers();
    assert.equal(timers.size,1);
    runTimers();
    assert.equal(sockets.length,2);
    chat.onclose=()=>chat.close();
    sockets[1].close();
    assert.equal(timers.size,0);
});

test('silent open socket reconnects even when the close handshake stalls',()=>{
    const {chat,sockets,timers,runTimers}=setup();
    const old=sockets[0];
    old.open();
    const initial=[...timers.keys()][0];
    old.onmessage({data:'{"type":"pong"}'});
    assert.equal(timers.has(initial),false);
    assert.ok([...timers.values()][0].ms>20000);
    old.close=()=>{};
    runTimers();
    assert.equal(chat.readyState,3);
    runTimers();
    assert.equal(sockets.length,2);
    sockets[1].open();
    old.onclose({});
    assert.equal(chat.readyState,1);
    assert.equal(timers.size,1);
    chat.close();
});
