export const inputLabel = "City";
import { createServer } from "node:http";
import { once } from "node:events";

export const variants = ["base", "broken", "fixed", "benign"] as const;
export type Variant = (typeof variants)[number];
export const dataset = {
  path: "/address",
  search: "/api/search",
  submit: "/api/selection",
  sink: "city-selection",
  records: [
    { query: "de", id: "city-101", label: "Dehradun" },
    { query: "del", id: "city-202", label: "Delhi" },
  ],
};

export function documentFor(variant: Variant) {
  if (!variants.includes(variant)) throw Error("Unknown fixture variant");
  return `<!doctype html><html lang="en"><meta charset="utf-8">
<title>Address selection</title>
<style>body{font:18px system-ui;margin:4rem;color:${variant === "benign" ? "#375672" : "#222"}}input{font:inherit}[aria-selected=true]{background:#cdf}</style>
<main><h1>Delivery address</h1>
<label for="city">${inputLabel}</label>
<input id="city" role="combobox" aria-label="${inputLabel}" autocomplete="off" aria-expanded="false" aria-controls="options" aria-autocomplete="list">
<div id="options" role="listbox" aria-label="Suggestions" hidden></div>
<output aria-label="Selection" data-sink="city-selection"></output></main>
<script>
const input=document.querySelector("input"), list=document.querySelector("#options"), result=document.querySelector("output"), root=document.documentElement
let sequence=0, current=null
function reset(){
 list.hidden=true; list.replaceChildren(); current=null
 input.setAttribute("aria-expanded","false")
 input.removeAttribute("aria-activedescendant")
}
async function submit(){
 if(!current) return
 const item=current
 const response=await fetch("/api/selection",{method:"POST",body:JSON.stringify({id:item.id})})
 if(response.status!==200) throw Error("Rejected")
 const receipt=await response.json()
 result.dataset.status=String(response.status)
 result.dataset.id=receipt.id
 result.textContent=item.label
 reset()
 root.dataset.submitted=String(++submissions)
}
let submissions=0
input.addEventListener("input",async()=>{
 const query=input.value, ticket=++sequence
 reset()
 if(!query)return
 const response=await fetch("/api/search?q="+encodeURIComponent(query))
 const items=await response.json()
 if(${variant === "broken" ? "true" : variant === "fixed" ? "ticket===sequence && query===input.value" : "ticket===sequence"}){
  reset()
  for(const item of items){
   const option=document.createElement("div")
   option.role="option";option.id="option-"+item.id
   option.textContent=item.label;option.dataset.entity=item.id
   option.ariaSelected="false"
   option.addEventListener("click",()=>{current=item;submit()})
   list.append(option)
  }
  list.hidden=items.length===0
  input.setAttribute("aria-expanded",String(!list.hidden))
 }
 root.dataset.processed=response.headers.get("x-bm-event")
})
input.addEventListener("keydown",e=>{
 if(e.key==="Escape") reset()
 if(e.key==="Enter") submit()
 if(e.key==="ArrowDown" && list.firstChild){
  const option=list.firstChild
  input.setAttribute("aria-activedescendant",option.id)
  option.ariaSelected="true"
  current={id:option.dataset.entity,label:option.textContent}
 }
})
root.dataset.ready="1"
</script></html>`;
}
export async function serve(variant: Variant, port = 0) {
  const html = documentFor(variant);
  const server = createServer((req, res) => {
    if (
      req.method !== "GET" ||
      req.url !== dataset.path ||
      req.headers.host !== new URL(origin).host
    ) {
      res.writeHead(404).end();
      return;
    }
    res.writeHead(200, {
      "Content-Type": "text/html; charset=utf-8",
      "Cache-Control": "no-store",
      "X-Content-Type-Options": "nosniff",
      "Content-Security-Policy":
        "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'",
    });
    res.end(html);
  });
  server.listen(port, "127.0.0.1");
  await once(server, "listening");
  const address = server.address();
  if (!address || typeof address === "string")
    throw Error("Loopback binding failed");
  const origin = `http://127.0.0.1:${address.port}`;
  return {
    origin,
    close: () =>
      new Promise<void>((resolve, reject) => {
        server.close((error) => (error ? reject(error) : resolve()));
        server.closeAllConnections();
      }),
  };
}
