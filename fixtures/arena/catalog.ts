import type { Variant } from "../combobox/server.ts";
import type { Dataset } from "../../packages/contracts/model.ts";

// Each fixture owns the UI and synthetic data. Expected paths and assertions
// live separately in tests. No URL, label or script comes from the candidate.
type Example = {
  markup: string;
  behavior: string;
  outputs: readonly string[];
  reconnect?: boolean;
};

export const examples = {
  dropdown: {
    markup: `<button aria-expanded="false" aria-controls="choices" id="toggle">Route</button>
 <div role="listbox" aria-label="Routes" id="choices" hidden></div>`,
    behavior: `
 const routes=[{id:"west",name:"West"},{id:"east",name:"East"}]
 const toggle=byId("toggle"),choices=byId("choices")
 toggle.onclick=()=>{
   toggle.disabled=true
   toggle.setAttribute("aria-expanded","true")
   choices.hidden=false
   const visible=routes.slice().sort((a,b)=>a.name.localeCompare(b.name))
   for(const [index,route] of visible.entries()){
    const item=document.createElement("button")
    item.setAttribute("role","option")
    item.textContent=route.name
    item.onclick=()=>{
      const selected=broken ? routes[index] : fixed ? visible[index] : route
      item.setAttribute("aria-selected","true")
      submit(selected.id)
    }
    choices.append(item)
   }
 }`,
    outputs: ["west", "east"],
  },
  dialog: {
    markup: `<button id="edit">Edit details</button>
 <section role="dialog" aria-label="Edit details" id="modal" hidden>
 <button id="dismiss">Dismiss</button></section>`,
    behavior: `
 const opener=byId("edit"),modal=byId("modal"),dismiss=byId("dismiss")
 let restore
 opener.onclick=()=>{
   restore=document.activeElement
   opener.disabled=true
   modal.hidden=false
   dismiss.focus()
 }
 dismiss.onclick=()=>{
   modal.hidden=true
   opener.disabled=false
   if(!broken)(fixed ? restore : opener).focus()
   submit(document.activeElement===opener ? "opener" : "lost-focus")
 }`,
    outputs: ["opener", "lost-focus"],
  },
  datepicker: {
    markup: `<button id="calendar" aria-expanded="false">Choose date</button>
 <div id="dates" hidden><button>28 February</button><button>29 February</button></div>`,
    behavior: `
 const calendar=byId("calendar"),dates=byId("dates")
 calendar.onclick=()=>{
   calendar.disabled=true
   calendar.setAttribute("aria-expanded","true")
   dates.hidden=false
 }
 for(const [offset,button] of [...dates.children].entries()){
  button.onclick=()=>{
   const day=28+offset
   const last=broken ? 28 : fixed ? new Date(Date.UTC(2028,2,0)).getUTCDate() : 29
   const date=new Date(Date.UTC(2028,1,Math.min(day,last)))
   submit(date.toISOString().slice(0,10))
  }
 }`,
    outputs: ["2028-02-28", "2028-02-29"],
  },
  wizard: {
    markup: `<section><button id="continue">Continue</button></section>
 <section hidden><button id="save">Save changes</button><button id="skip">Skip changes</button></section>
 <section hidden><h2>Confirm</h2></section><section hidden><h2>Complete</h2></section>`,
    behavior: `
 const panels=document.querySelectorAll("section")
 let step=0
 function next(){
   panels[step].hidden=true
   panels[++step].hidden=false
 }
 byId("continue").onclick=next
 byId("skip").onclick=()=>{next();submit(panels[step].textContent)}
 byId("save").onclick=()=>{
  const save=()=>{if(!fixed||step===1)next()}
  save()
  // The affected release calls its completion handler twice.
  if(broken||fixed)save()
  submit(panels[step].textContent)
 }`,
    outputs: ["Confirm", "Complete"],
  },
  cart: {
    markup: `<p>Unit price 12.50</p><p id="subtotal">12.50</p>
 <button id="add">Add one</button><button id="review">Review cart</button>`,
    behavior: `
 const linePrice=1250
 let quantity=1, subtotal=linePrice
 byId("add").onclick=()=>{
  quantity+=1
  if(!broken)subtotal+=linePrice
  byId("subtotal").textContent=(subtotal/100).toFixed(2)
  byId("add").disabled=true
 }
 byId("review").onclick=()=>submit(String(fixed ? quantity*linePrice : subtotal))`,
    outputs: ["1250", "2500"],
  },
  offline: {
    markup: `<button id="sync">Queue draft</button><p id="status"></p>`,
    behavior: `
 const queue=[],written=[]
 function update(){
  byId("status").textContent=navigator.onLine ? "Connected" : "Offline"
  root.dataset.online=String(navigator.onLine)
 }
 window.addEventListener("offline",update)
 window.addEventListener("online",()=>{
  update()
  // A retry races the original write when the browser reconnects.
  const pending=broken||fixed ? [...queue,...queue] : queue
  const records=fixed ? [...new Set(pending)] : pending
  for(const item of records)written.push(item)
  queue.length=0
  submit(String(written.length))
 })
 byId("sync").onclick=()=>{
  if(navigator.onLine)throw Error("Expected offline mode")
  queue.push("draft-1")
  byId("sync").disabled=true
  root.dataset.queued=String(queue.length)
 }
 update()`,
    outputs: ["1", "2"],
    reconnect: true,
  },
} as const satisfies Record<string, Example>;
export type Family = keyof typeof examples;
export const families = Object.keys(examples) as Family[];

export function fixture(family: Family, variant: Variant) {
  const example: Example = examples[family];
  const data: Dataset = {
    path: `/arena/${family}`,
    search: "/unused",
    submit: "/receipt",
    sink: "observed",
    records: example.outputs.map((id) => ({ id, label: id, query: "" })),
  };
  // Only trusted literals from the in-tree examples enter this document. The
  // sink records an approved observable through a real intercepted HTTP POST.
  const html = `<!doctype html><html lang="en"><meta charset="utf-8">
 <title>BranchMind synthetic component</title>
 <style>body {color:${variant === "benign" ? "#264b6a" : "#222"}}</style>
 <main>${example.markup}<output data-sink="observed"></output></main>
 <script>
 "use strict"
 const broken=${variant === "broken"},fixed=${variant === "fixed"}
 const byId=id=>document.getElementById(id)
 const root=document.documentElement,result=document.querySelector("output")
 async function submit(id){
  if(root.dataset.busy||root.dataset.submitted)throw Error("Repeated receipt")
  root.dataset.busy="1"
  const response=await fetch("/receipt",{method:"POST",body:JSON.stringify({id})})
  const data=await response.json()
  result.dataset.id=data.id
  result.dataset.status=String(response.status)
  result.textContent=data.id
  root.dataset.submitted="1"
  delete root.dataset.busy
 }
 ${example.behavior}
 root.dataset.ready="1"
 </script></html>`;
  return { html, data, reconnect: example.reconnect === true };
}
