"use client";
import {useState} from "react";
import type {SimilarityEvidence} from "@/lib/types";

function Highlight({source,ranges}:{source:string;ranges:[number,number][]}) {
 const bytes = new TextEncoder().encode(source);
 const decode=(a:number,b:number)=>new TextDecoder().decode(bytes.slice(a,b));
 const merged:[number,number][]=[];
 for(const [a,b] of [...ranges].sort((x,y)=>x[0]-y[0])){
   if(a<0||b>bytes.length||a>=b)continue;
   const last=merged.at(-1);
   if(last && a<=last[1]) last[1]=Math.max(last[1],b); else merged.push([a,b]);
 }
 let offset=0;
 return <pre className="overflow-auto whitespace-pre-wrap break-all rounded border p-3 text-xs">{merged.map(([a,b])=>{
   const prefix=decode(offset,a);offset=b;
   return <span key={a}>{prefix}<mark className="bg-amber-200 text-black">{decode(a,b)}</mark></span>;
 })}{decode(offset,bytes.length)}</pre>;
}
export function EvidenceViewer({rows,onClose}:{rows:SimilarityEvidence[];onClose:()=>void}){
 const [index,setIndex]=useState(0);const row=rows[Math.min(index,rows.length-1)];
 return <section className="space-y-3 rounded-md border p-4">
  <div className="flex items-center justify-between"><h2 className="font-semibold">Similarity evidence</h2><button onClick={onClose}>Close</button></div>
  <p className="text-sm">Similarity is a review signal, not a plagiarism verdict. Highlighted spans are matching token fingerprints.</p>
  {!row?<p>No evidence available (no matching fingerprints, unsupported format, or scan not finished).</p>:<>
   <label>Compare with <select value={index} onChange={e=>setIndex(Number(e.target.value))}>{rows.map((r,i)=><option value={i} key={r.OtherID}>{r.Score.toFixed(1)}% similarity — {r.OtherID}</option>)}</select></label>
   <div className="grid gap-3 md:grid-cols-2">
    <Highlight source={row.Left} ranges={row.Matches.map(m=>[m.LeftStart,m.LeftEnd])}/>
    <Highlight source={row.Right} ranges={row.Matches.map(m=>[m.RightStart,m.RightEnd])}/>
   </div>
  </>}
 </section>;
}
