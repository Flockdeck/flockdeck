// Talks to the running host as the browser client does: GET /, then the
// WebSocket protocol. Usage: node probe.js <state dir> <method[=json]>...
const fs=require('fs');
const info=JSON.parse(fs.readFileSync(process.argv[2]+'/host.json','utf8'));
const addr=info.addr||info.Addr, token=info.token||info.Token;
(async()=>{
  const r=await fetch('http://'+addr+'/'); const body=await r.text();
  console.log('GET /', r.status, 'bytes='+body.length, 'title='+(body.match(/<title>(.*?)<\/title>/)||[])[1]);
  const ws=new WebSocket('ws://'+addr+'/ws',{protocols:['flockdeck.v1','token.'+token],headers:{Origin:'http://'+addr}});
  ws.binaryType='arraybuffer';
  const calls=[['hello',{major:1,minor:0,clientVersion:'probe'}],...process.argv.slice(3).map(a=>{const i=a.indexOf('=');return i<0?[a,{}]:[a.slice(0,i),JSON.parse(a.slice(i+1))]})];
  let n=0;
  const send=()=>{const [method,params]=calls[n];const p=Buffer.from(JSON.stringify({id:n+1,method,params}));const h=Buffer.alloc(5);h[0]=1;ws.send(Buffer.concat([h,p]))};
  ws.onopen=send;
  ws.onerror=e=>{console.log('ws error',e.message);process.exit(1)};
  ws.onmessage=e=>{const m=JSON.parse(Buffer.from(e.data).subarray(5).toString());if(m.id!==n+1)return;
    console.log(calls[n][0], JSON.stringify(m.result??m.error));
    if(++n<calls.length) send(); else {ws.close();process.exit(0)}};
  setTimeout(()=>{console.log('timeout');process.exit(1)},15000);
})();
