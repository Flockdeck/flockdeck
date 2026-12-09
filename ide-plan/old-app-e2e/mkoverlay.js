const fs=require('fs'),path=require('path');
const [S,NEW,OLD,FEED]=process.argv.slice(2);
const pub=fs.readFileSync(S+'/keys/test.pub','utf8').trim();
function sub(src,out,pairs){let t=fs.readFileSync(src,'utf8').replace(/\r\n/g,'\n');
 for(const [re,to] of pairs){if(!re.test(t))throw new Error('no match '+re+' in '+src);t=t.replace(re,to)}
 fs.writeFileSync(out,t)}
for(const [name,root] of [['new',NEW],['old',OLD]]){
  const rep={};
  const add=(rel,pairs)=>{const out=S+'/overlay/'+name+'-'+path.basename(rel);sub(root+'/'+rel,out,pairs);rep[root+'/'+rel]=out};
  add('internal/selfupdate/releasekey.go',[[/^const releaseKey = `[^`]*`/m,'const releaseKey = "'+pub+'"'],[/^const releaseKeyStandby = "[^"]*"/m,'const releaseKeyStandby = releaseKeyStandbyPlaceholder']]);
  add('internal/selfupdate/site.go',[[/siteURL      = Site\n/,'siteURL      = "'+FEED+'"\n'],[/githubAPIURL = "https:\/\/api.github.com"/,'githubAPIURL = "'+FEED+'/gh"'],[/githubURL    = "https:\/\/github.com"/,'githubURL    = "'+FEED+'/ghweb"']]);
  if(name==='new') add('ide/internal/update/releases.go',[[/const githubAPI = "https:\/\/api.github.com"/,'const githubAPI = "'+FEED+'/gh"']]);
  fs.writeFileSync(S+'/overlay/'+name+'.json',JSON.stringify({Replace:rep},null,1));
}
