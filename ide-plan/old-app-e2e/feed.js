// Local stand-in for dl.flockdeck.ai and GitHub (:18777), and a proxy that
// refuses everything else (:18778) so that nothing leaves this machine.
const http=require('http'),fs=require('fs'),crypto=require('crypto');
const S=process.argv[2], FEED='http://127.0.0.1:18777';
const log=l=>fs.appendFileSync(S+'/feed.log',new Date().toISOString()+' '+l+'\n');
const mode=()=>{try{return fs.readFileSync(S+'/feed-mode','utf8').trim()}catch{return 'ok'}};
const other=crypto.generateKeyPairSync('ed25519').privateKey;
function serve(res,name){
  let data; try{data=fs.readFileSync(S+'/dist/'+name)}catch{res.writeHead(404);return res.end()}
  if(mode()==='tamper'&&name==='flockdeck_v1.0.0_windows_amd64.zip'){data=Buffer.from(data);data[data.length>>1]^=0xff}
  if(mode()==='badsig'&&name.endsWith('.sig')){
    data=Buffer.from(crypto.sign(null,fs.readFileSync(S+'/dist/'+name.slice(0,-4)),other).toString('base64')+'\n')}
  res.writeHead(200,{'Content-Length':data.length});res.end(data);
}
const release=()=>({tag_name:'v1.0.0',name:'v1.0.0',body:'',html_url:FEED+'/notes',draft:false,prerelease:false,
  assets:fs.readdirSync(S+'/dist').filter(n=>n!=='latest.json'&&!n.startsWith('manifest')).map(n=>({name:n,browser_download_url:FEED+'/ghdl/'+n,size:fs.statSync(S+'/dist/'+n).size}))});
http.createServer((req,res)=>{
  const p=req.url.split('?')[0];
  log('feed ['+mode()+'] '+req.method+' '+req.url);
  const gh='/gh/repos/Flockdeck/flockdeck/releases';
  const json=v=>{res.writeHead(200,{'Content-Type':'application/json'});res.end(JSON.stringify(v))};
  if(p===gh) return json([release()]);
  if(p===gh+'/latest'||p===gh+'/tags/v1.0.0') return json(release());
  if(p==='/latest.json') return serve(res,'latest.json');
  let m=p.match(/^\/(?:v1\.0\.0|ghdl|ghweb\/Flockdeck\/flockdeck\/releases\/download\/v1\.0\.0)\/([^\/]+)$/); if(m) return serve(res,m[1]);
  res.writeHead(404);res.end();
}).listen(18777,'127.0.0.1');
const proxy=http.createServer((req,res)=>{log('BLOCKED '+req.method+' '+req.url);res.writeHead(502);res.end()});
proxy.on('connect',(req,sock)=>{log('BLOCKED CONNECT '+req.url);sock.end('HTTP/1.1 502 Bad Gateway\r\n\r\n')});
proxy.listen(18778,'127.0.0.1');
