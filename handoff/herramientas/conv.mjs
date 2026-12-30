import fs from 'fs';import {pathToFileURL} from 'url';
const {FLOWS,PROCESSES,CONTROLS,NOTES}=await import(pathToFileURL('C:/code/wiki-demo/tu-agent/source.mjs'));
const col={p:'blue',d:'amber',s:'red',rec:'green',com:'orange',exp:'teal',cue:'violet'},rt={v:'down',h:'across',L:'left',R:'right',U:'elbow'},kd={d:'decision',s:'stop',e:'end'},tn={o:'good',s:'bad'};
const dg=f=>({title:f.t,intro:f.i,colour:col[f.f],icon:f.ic,steps:f.n.map(n=>({id:n.id,row:n.r,column:n.c||0,kind:kd[n.k]||'action',actor:n.w,icon:n.ic,title:n.t,summary:n.q,inner:n.z,rule:n.g,warning:n.x,note:n.f,symbol:n.sym,examples:n.e?.map(e=>({situation:e[0],result:e[1],tone:tn[e[2]]})),citations:n.s.map(s=>({file:s[0],find:s[1],lines:s[2]})),tests:n.p?.map(p=>({file:p[0],name:p[1],title:p[2]}))})),arrows:f.e.map(e=>({from:e[0],to:e[1],route:rt[e[2]],label:e[3]||undefined,lane:e[4]==2?2:undefined}))});
const inner={};for(const k in FLOWS)if(k!='tdd')inner[k]=dg(FLOWS[k]);
const w='proto/docs/wiki/source';fs.mkdirSync(w,{recursive:true});
const link=h=>'tdd/'+h;
fs.writeFileSync(w+'/tdd.json',JSON.stringify({root:dg(FLOWS.tdd),inner},null,1));
fs.writeFileSync(w+'/index.json',JSON.stringify({title:'x',description:'y',language:'en',actors:[['you','hand'],['claude','cpu'],['program','cpu']].map(([id,icon])=>({id,label:id,icon})),areas:PROCESSES.map(a=>({title:a[0],colour:col[a[2]],processes:a[1].map(p=>({id:p[0],title:p[1],description:p[2],icon:p[3]}))})),notes:NOTES.map(n=>({title:n[0],text:n[1],link:link(n[2])})),rules:{title:'r',description:'d',icon:'scale',groups:[{title:'g',description:'d',colour:'red',icon:'shield-check',items:CONTROLS.map(c=>({text:c[1],link:link(c[2])}))}]}},null,1));
