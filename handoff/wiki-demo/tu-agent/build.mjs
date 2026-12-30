// Checks every citation against the repo, asks the graph for usage and tests, writes data.js
import fs from 'fs';import os from 'os';import {execFile} from 'child_process';import {promisify} from 'util';import {FLOWS,PROCESSES,CONTROLS,NOTES} from './source.mjs';
const R='C:/code/tu-agent',TU=os.homedir()+'/.tu-agent/bin/tu-agent'+(process.platform=='win32'?'.exe':''),run=promisify(execFile),bad=[],sh=async(c,a)=>(await run(c,a,{cwd:R,maxBuffer:9e6})).stdout;
const cache={},lines=f=>cache[f]??=fs.existsSync(R+'/'+f)?fs.readFileSync(R+'/'+f,'utf8').split(/\r?\n/):(bad.push('no file '+f),[]);
const find=(f,t,w)=>{const l=lines(f),h=l.map((x,i)=>x.includes(t)?i:-1).filter(i=>i>=0);if(h.length!=1)bad.push(`${w}: ${h.length} matches for "${t}" in ${f}`);return (h[0]??0)+1};
const sha=(await sh('git',['rev-parse','HEAD'])).trim(),dirty=(await sh('git',['status','--porcelain','-uno'])).trim();if(dirty)bad.push('repo has local changes');
const syms=[...new Set(Object.values(FLOWS).flatMap(f=>f.n.map(n=>n.sym)).filter(Boolean))],G={};
await Promise.all(syms.map(async s=>{const o=await sh(TU,['graph','impact',s,'--depth','1']),u=[],t=[];let f='';for(const l of o.split(/\r?\n/)){const a=l.match(/^\*\*(.+?)\*\*/);if(a){f=a[1];continue}const m=l.match(/^\s+- `(.+?)` \(line (\d+)\) via (\w+)/);if(!m)continue;if(f.endsWith('_test.go')){if(/^Test/.test(m[1]))t.push([f,+m[2],m[1]])}else u.push([f,+m[2],m[1]])}
 // the graph misses calls made inside cobra command literals: cross-check with a search
 const own=await sh('git',['grep','-nE',`\\b${s.split('.').pop()}\\(`,'--','*.go']).catch(()=>'');for(const l of own.split('\n')){const m=l.match(/^(.+?):(\d+):(.*)$/);if(!m||m[1].endsWith('_test.go')||/^\s*(\/\/|func )/.test(m[3]))continue;const c=lines(m[1]);let i=+m[2]-1;while(i>0&&!/^(func |var \w+ = )/.test(c[i]))i--;const name=(c[i].match(/^func (?:\([^)]*\) )?(\w+)/)||c[i].match(/^var (\w+)/)||[])[1];if(name&&!u.some(x=>x[0]==m[1]&&x[2].split('.').pop()==name))u.push([m[1],+m[2],name,1])}
 G[s]={u,t}}));
for(const [k,f] of Object.entries(FLOWS)){const ids=f.n.map(n=>n.id);if(new Set(ids).size!=ids.length)bad.push(k+': repeated id');
 for(const e of f.e)for(const i of e.slice(0,2))if(!ids.includes(i))bad.push(`${k}: edge to ${i}`);
 for(const [i,j,m] of f.e){const A=f.n.find(n=>n.id==i),Z=f.n.find(n=>n.id==j);if(!A||!Z)continue;const lo=Math.min(A.r,Z.r),hi=Math.max(A.r,Z.r);if((m=='v'||m=='U')&&f.n.some(n=>n!=A&&n!=Z&&(n.c||0)==(A.c||0)&&n.r>=lo&&n.r<=hi))bad.push(`${k}: arrow ${i}-${j} crosses a step`)}
 for(const n of f.n){const w=k+'/'+n.id;if(n.z&&!FLOWS[n.z])bad.push(w+': no inner '+n.z);if(!n.k?.match(/[se]/)&&!n.w)bad.push(w+': no owner');
  if((n.k!='e'||n.s.length)&&!n.s.length)bad.push(w+': no source');
  if(n.k!='s'&&n.k!='e'&&!f.e.some(e=>e[0]==n.id))bad.push(w+': no way out');
  n.s=n.s.map(([a,t,c])=>{const l=find(a,t,w);return [a,l,lines(a).slice(l-1,l-1+c).join('\n').replace(/\t/g,'  ')]});
  n.p=(n.p||[]).map(([a,t,x])=>[a,find(a,'func '+t+'(',w),x,t]);if(n.sym){n.u=G[n.sym].u;n.o=G[n.sym].t.filter(x=>!n.p.some(p=>p[3]==x[2]))}}}
for(const [,,h] of [...CONTROLS,...NOTES]){const [a,b]=h.split('/');if(!FLOWS[a]?.n.some(n=>n.id==b))bad.push('bad link '+h)}
for(const [,ks] of PROCESSES)for(const p of ks)if(p[4]&&!fs.existsSync(R+'/'+p[4]))bad.push('no path '+p[4]);
if(bad.length){console.error(bad.join('\n'));process.exit(1)}
fs.writeFileSync('data.js','const DATA='+JSON.stringify({repo:'tu-agent',url:'https://github.com/carlosneir4/tu-agent',sha,flows:FLOWS,processes:PROCESSES,controls:CONTROLS,notes:NOTES}).replace(/<\//g,'<\\/'));
const N=Object.values(FLOWS).flatMap(f=>f.n);console.log(`ok: ${Object.keys(FLOWS).length} diagrams, ${N.length} steps, ${N.flatMap(n=>n.s).length} sources, ${N.flatMap(n=>n.p).length} tests, you:${N.filter(n=>n.w=='you').length}`);
for(const s in G)console.log(s.padEnd(24),'graph',G[s].u.filter(x=>!x[3]).length,'search',G[s].u.filter(x=>x[3]).length,'tests',G[s].t.length,G[s].u.map(x=>x[2]).join(','));
