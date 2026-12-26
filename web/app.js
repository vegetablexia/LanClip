"use strict";

const $ = id => document.getElementById(id);

// Draw the whole scene once at pixel-art resolution. Only the stars and meteors
// move (in CSS), so an idle management tab doesn't keep redrawing the canvas.
function drawSkyline(night) {
  const ctx = $("skyline").getContext("2d");
  const W = 800, H = 168, sun = 556, horizon = 128;
  let seed = 855431;
  const rand = n => Math.floor((seed = seed * 16807 % 2147483647) / 2147483647 * n);
  const pick = arr => arr[rand(arr.length)];
  const rect = (x,y,w,h,c) => { ctx.fillStyle = c; ctx.fillRect(x,y,w,h); };
  function line(x,y,X,Y,c,w=1) {
    const steps = Math.max(Math.abs(X-x),Math.abs(Y-y),1);
    for (let i=0; i<=steps; i++) rect(Math.round(x+(X-x)*i/steps),Math.round(y+(Y-y)*i/steps),w,w,c);
  }
  function gradient(y,h,colors) {
    const g = ctx.createLinearGradient(0,y,0,y+h);
    colors.forEach((c,i) => g.addColorStop(i/(colors.length-1), c));
    return g;
  }
  function glow(x,y,rx,ry,c) {
    ctx.save(); ctx.translate(x,y); ctx.scale(rx,ry);
    const g = ctx.createRadialGradient(0,0,0,0,0,1);
    g.addColorStop(0,c); g.addColorStop(1,c.slice(0,7)+"00");
    rect(-1,-1,2,2,g); ctx.restore();
  }
  const hot = night ? "#46deff" : "#ff6897";
  const pink = night ? "#89acff" : "#ff85c2";
  const purple = night ? "#346ddc" : "#a25aff";
  const gold = night ? "#afffff" : "#ffbc72";
  const ink = "#0c0924";
  rect(0,0,W,H,gradient(0,135,night ?
    ["#100d35","#192163","#294da8","#37bada","#6853ba"] :
    ["#211046","#4c228e","#9c42ce","#f561a9","#ffae89"]));
  glow(sun,89,293,136,night?"#51ecffd0":"#ff4872f5");
  glow(sun,108,150,120,night?"#b2ffffa6":"#ff993fd1");
  glow(310,38,159,90,"#6024ea82");

  for(let i=0;i<430;i++){
    const x=rand(W),y=rand(94),c=pick(["#a6beff88","#ffe3f587","#eee1ffcf","#9084e3"]);
    rect(x,y,1,1,c);
    if(rand(26)===0){
      glow(x,y,8,8,"#e9d3ff5a");
      rect(x-2,y,5,1,c); rect(x,y-2,1,5,c); rect(x,y,1,1,"#fff9fd");
    }
  }
  // The sunset has progressively wider scan lines. The night sky has a full moon.
  const r=night?40:49, cy=night?62:73;
  const disc=gradient(cy-r,r*2,night?
    ["#ffffff","#d7ffff","#7ce6ff"]:["#fffac4","#ffd073","#ff9376","#ff4898"]);
  glow(sun,cy,r*1.52,r*1.52,night?"#95ecffbf":"#ffdb57d9");
  for(let y=-r;y<=r;y++){
    const width=Math.round(Math.sqrt(r*r-y*y));
    if(!night && y>=-7 && (y+7)%8 < 1+Math.floor((y+7)/14)) continue;
    rect(sun-width,cy+y,width*2+1,1,disc);
  }
  if(night){
    for(let i=0;i<35;i++){
      const x=rand(53)-26,y=rand(47)-23;
      rect(sun+x,cy+y,rand(6)+3,rand(3)+1,"#659ce72b");
    }
  }
  // Wisps catch the light where they cross the horizon.
  for(let i=0;i<62;i++){
    const x=258+rand(550), y=18+rand(86), n=rand(46)+10;
    if(Math.abs(x-sun)<r+6 && y<68) continue;
    const c=pick([pink,hot,purple,"#d687ff"]);
    rect(x-n,y,n*2,1,c+"55");
    for(let j=0;j<7;j++)rect(x-rand(n),y-rand(4),rand(n)+3,1,c+"46");
    rect(x-rand(n),y+1,rand(n)+5,1,c+"c9");
  }
  // Broken ridges, then several layers of towers from mist to foreground.
  for(let k=0;k<3;k++){
    let dy=0;
    for(let x=0;x<W;x++){
      dy=Math.max(-4,Math.min(4,dy+rand(3)-1));
      const y=Math.round(110+k*7-Math.min(25,Math.abs(x-sun)*0.17)+
        5*Math.sin((x+k*17)/22)+3*Math.sin(x/7+k)+dy);
      rect(x,y,1,145-y,[purple+"95",night?"#3063af":"#963fbb",night?"#2745a0":"#6533a4"][k]);
    }
  }
  const windows = [hot,pink,gold,"#ff63dc","#5bfaff","#a3bcff","#8273ff","#975dff"];
  function tower(x,y,w,base,layer,beacon=false) {
    const side=Math.max(2,Math.floor(w/3)), left=x<sun;
    const wall=left?x+w-side:x;
    const edge=left?x+w-1:x, light=pick(windows);
    rect(x,y,w,base-y,["#56349d","#311e74","#191144","#100d31"][layer]);
    rect(wall,y,side,base-y,[purple,"#7441c7","#452592","#291361"][layer]);
    rect(edge,y,1,Math.floor((base-y)*.6),pink+"ab");
    if(w>9){
      const roof=rand(5)+1;
      rect(x+2,y-roof,w-5,roof,layer>1?"#211453":"#5933a3");
      rect(x+2,y-roof,w-5,1,light+"ac");
    }
    if(beacon||rand(7)===0){
      const h=beacon?23:rand(9)+5, tx=x+Math.floor(w/2);
      rect(tx-2,y-8,5,8,"#22104b"); rect(tx,y-h,1,h,ink);
      if(beacon){
        rect(tx-1,y-14,3,10,"#25114e"); rect(tx,y-11,1,6,light);
        rect(tx-3,y-6,7,1,hot); rect(tx-2,y-15,5,1,"#28184d");
      }
      glow(tx,y-h,6,6,hot+"bc"); rect(tx,y-h,1,2,"#ffebf5");
    }
    const stripe=rand(4), col=rand(2)+1;
    for(let yy=y+3;yy<base-1;yy+=layer>1?3:2){
      const c=pick(windows);
      if(stripe===1){
        if(rand(3))rect(x+2,yy,w-3,1,light+(rand(3)?"7c":"ed"));
      }else for(let xx=x+1;xx<x+w-col;xx+=col+1){
        if(rand(5)<2)rect(xx,yy,col,1,(rand(3)?light:c)+(rand(2)?"ee":"80"));
      }
    }
    if(layer>1 && w>=12){
      const sx=left?x+1:x+w-4;
      const len=Math.floor((base-y)*.57);
      rect(sx,y+2,3,len,"#150d36");
      rect(sx+1,y+2,1,len,light);
      glow(sx,y+len/2,5,len,light+"6a");
      if(stripe===3)rect(x,y+6,w,2,pink);
    }
  }
  for(let layer=0;layer<3;layer++){
    for(let x=180;x<W;){
      const w=4+rand(7+layer*4);
      const range=Math.min(1,Math.abs(x-sun)/109);
      const height=4+rand(10)+Math.floor((9+rand(27))*range)-layer*2;
      tower(x,horizon-height,w,horizon,layer);
      x+=w+rand(3);
    }
    if(layer===0)glow(sun,119,116,28,hot+"d8");
  }
  tower(346,61,23,horizon,2,true);
  tower(391,71,17,horizon,2);
  tower(423,52,17,horizon,2,true);
  tower(420,71,23,horizon,2);
  tower(454,79,15,horizon,2);
  tower(610,81,13,horizon,2,true);
  tower(628,61,18,horizon,2);
  tower(640,73,13,horizon,2);
  tower(720,54,25,horizon,2,true);
  tower(755,28,30,horizon,3,true);
  tower(782,49,24,horizon,3);
  rect(0,horizon-2,W,3,"#331366");
  for(let i=0;i<155;i++) rect(240+rand(560),horizon-2,rand(5)+1,1,pick(windows));
  // Harbour reflections sample the skyline and break it into small ripples.
  rect(0,horizon,W,H-horizon,gradient(horizon,H-horizon,["#522983","#25165f","#110e30"]));
  glow(sun,horizon,96,49,hot+"bc");
  const strip=ctx.getImageData(0,83,W,45).data;
  for(let i=0;i<2650;i++){
    const x=260+rand(540), y=rand(H-horizon), offset=((43-y)*W+x)*4;
    rect(x-rand(4),horizon+y,rand(8)+2,1,
      "rgba("+strip[offset]+","+strip[offset+1]+","+strip[offset+2]+",0.54)");
    if(Math.abs(x-sun)<(33-y*.45) && rand(2))rect(x,horizon+y,rand(13)+1,1,pick([hot,pink,gold])+"cc");
  }
  for(let i=0;i<20;i++){
    const x=275+rand(520);
    for(let j=0;j<10;j++)rect(x+rand(6),horizon+rand(32),rand(5)+1,1,windows[i%8]+"78");
  }
  for(const [x,y,w] of [[243,24,42],[280,65,42],[329,106,39],[366,120,24],[390,138,32],[742,85,26],[771,73,35]])tower(x,y,w,H,3);
  rect(600,154,200,16,ink); rect(599,153,201,2,"#7538af");
  rect(648,142,152,26,ink); rect(645,140,155,3,"#351764"); rect(645,140,155,1,pink);
  rect(649,145,56,1,"#352160"); rect(649,149,15,1,"#48307d");
  for(let x=706;x<800;x+=22){
    rect(x,128,2,13,ink); rect(x,128,2,1,pink);
  }
  rect(706,128,94,2,ink); rect(706,134,94,1,ink);
  // Rooftop power lines and warning beacons.
  for(let x=0;x<240;x++){
    const y=Math.round(-12+x*.5-x*x*.00269);
    rect(622+x,y,1,1,ink); rect(622+x,y+5,1,1,ink);
    rect(646+x,Math.round(y*1.65),1,1,ink);
  }
  rect(770,0,4,131,ink); rect(757,6,32,3,ink); rect(760,15,27,2,ink);
  for(let x=760;x<789;x+=8)rect(x,2,2,4,ink);
  glow(769,42,15,25,"#ef279a73");
  rect(766,28,9,29,"#ff7fc7"); rect(767,29,7,27,"#981568");
  for(let y=31;y<56;y+=6){
    rect(768,y,5,1,"#fff3bc"); rect(770,y-1,1,5,"#ffe9ff"); rect(768,y+2,5,1,"#ffe9ff");
  }

  // The little listener, seen from the back. One row per pixel of the silhouette.
  const X=681, Y=85, fur="#100b29";
  const sprite=(x,y,w,h,c)=>rect(X+x,Y+y,w,h,c);
  const outline=(a,b,x,y,c,w)=>line(X+a,Y+b,X+x,Y+y,c,w);
  for(let i=0;i<55;i++){
    let half=i<12?Math.min(15,Math.round(6+i*1.15)):i<26?16-Math.floor((i-12)*.38):
      i<36?9:Math.min(15,Math.floor(9+(i-36)*.54));
    const shift=i<26?-2:0;
    sprite(shift-half,i,half*2,1,fur);
    sprite(shift-half,i,1,1,i<29?gold:pink);
    if(i>29)sprite(shift-half+1,i,2,1,"#5e2468");
    if(i>37)sprite(shift+half-1,i,1,1,"#6643b8");
  }
  for(let i=0;i<14;i++){
    sprite(-17,-6+i,1+i,1,fur); sprite(12-i,-6+i,1+i,1,fur);
    sprite(-17,-6+i,1,1,gold); sprite(12,-6+i,1,1,"#b36aff");
    if(i<10){sprite(-16+i,-6+i,1,1,pink);sprite(11-i,-6+i,1,1,"#ff9bcc");}
  }
  outline(-15,-3,-14,5,"#993969",1); outline(10,-1,9,5,"#64215e",1);
  outline(-13,27,-2,30,"#e43282",2); outline(-1,30,9,27,"#a4358f",2);
  sprite(-10,28,5,2,"#ffb59b"); sprite(-5,30,4,1,"#ff6386");
  outline(-17,11,-10,2,"#30235e",3); outline(-10,2,4,2,"#30235e",3); outline(4,2,11,11,"#30235e",3);
  outline(-17,10,-10,1,pink,1); outline(-9,1,4,1,pink,1); outline(5,2,12,10,"#9361fc",1);
  for(const x of [-20,8]){
    sprite(x+2,10,5,15,"#090920"); sprite(x,12,9,11,"#090920");
    sprite(x+1,13,7,9,"#8746e9"); sprite(x+2,12,5,11,"#bf68fa");
    sprite(x+2,14,5,7,"#220e48"); sprite(x+3,13,3,9,"#220e48");
    sprite(x+3,16,3,3,"#ffbcfa");
    glow(X+x+4,Y+17,11,11,"#fa44ff6e");
  }
  const tail=[[7,48],[19,51],[29,51],[34,47],[34,43],[30,40],[27,41]];
  for(let i=1;i<tail.length;i++){
    const [x,y]=tail[i-1], [x1,y1]=tail[i];
    outline(x,y,x1,y1,fur,5); outline(x,y,x1,y1,"#5a3091",1);
  }
  sprite(27,41,4,1,pink);
  for(const [x,y] of [[440,48],[610,105],[354,114],[743,85],[479,111]])glow(x,y,12,12,pink+"70");
}

// Icon library. Only these static paths are used for SVG content.
const icons = {
  clipboard:"M9 5H6a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-3 M10 2h4a1.5 1.5 0 0 1 1.5 1.5V6h-7V3.5A1.5 1.5 0 0 1 10 2Z M8 12h8 M8 16h5",
  settings:"M10 2h4l.6 2.3 2.2 1.3 2.3-.7 2 3.5-1.7 1.7v3.5l1.7 1.9-2 3.5-2.3-.7-2.2 1.3L14 22h-4l-.6-2.4-2.2-1.3-2.3.7-2-3.5 1.7-1.9v-3.5L2.9 8.4l2-3.5 2.3.7 2.2-1.3Z M15.4 12a3.4 3.4 0 1 1-6.8 0 3.4 3.4 0 0 1 6.8 0",
  terminal:"M5 4h14q2 0 2 2v12q0 2-2 2H5q-2 0-2-2V6q0-2 2-2Z M7 9l3 3-3 3 M13 15h4",
  power:"M12 2v10 M6.6 5.4a9 9 0 1 0 10.8 0",
  windows:"M2 3.5 10.8 2.3v8.8H2z M12.5 2.1 22 1v10.1h-9.5z M2 12.8h8.8v8.8L2 20.4z M12.5 12.8H22V23l-9.5-1.2z",
  edit:"m14.5 5.5 4 4 M4 16l13-13q1-1 2 0l2 2q1 1 0 2L8 20l-5 1Z",
  network:"M9 3h6v5H9zM3 16h6v5H3zM15 16h6v5h-6zM12 8v4m-6 4v-4h12v4",
  radio:"M13.5 12a1.5 1.5 0 1 1-3 0 1.5 1.5 0 1 1 3 0 M7.8 7.8a6 6 0 0 0 0 8.4m8.4-8.4a6 6 0 0 1 0 8.4 M5 5a10 10 0 0 0 0 14M19 5a10 10 0 0 1 0 14",
  copy:"M10 9h9q2 0 2 2v8q0 2-2 2h-9q-2 0-2-2v-8q0-2 2-2Z M4.5 15H4q-1.5 0-1.5-2V5q0-2 2-2H13q2 0 2 2v.5",
  pause:"M6 4h4v16H6zM14 4h4v16h-4z",play:"M6 3.5 21 12 6 20.5Z",
  moon:"M20.8 14a9 9 0 0 1-11-11A9.3 9.3 0 1 0 20.8 14Z M17 3v5m-2.5-2.5h5",
  sun:"M17 12a5 5 0 1 1-10 0 5 5 0 0 1 10 0 M12 1.5V4m0 16v2.5M1.5 12H4m16 0h2.5M4.6 4.6l1.8 1.8m11.2 11.2 1.8 1.8m0-14.8-1.8 1.8M6.4 17.6l-1.8 1.8",
  shuffle:"M3 6h3c5 0 7 12 12 12h3m-3-3 3 3-3 3M3 18h3q2 0 4-3M14 9q2-3 4-3h3m-3-3 3 3-3 3",
  wifi:"M2 8a16 16 0 0 1 20 0 M5 12a11 11 0 0 1 14 0 M8 16a6 6 0 0 1 8 0 M12 20h.01",
  alert:"M10 4q2-3.4 4 0l8 14q1.4 2.5-1.7 2.5H3.7Q.6 20.5 2 18Z M12 9v4m0 3v.2",
  check:"M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M7.5 12l3 3 6-6",
  bolt:"M13.5 2 3 14h8l-.6 8L21 10h-8Z",
  expand:"M4 9V4h5m6 0h5v5m0 6v5h-5m-6 0H4v-5",
  shrink:"M9 4v5H4m16 0h-5V4M4 15h5v5m6 0v-5h5",
  x:"M6 6l12 12m0-12L6 18",
  image:"M5 3h14q2 0 2 2v14q0 2-2 2H5q-2 0-2-2V5q0-2 2-2ZM10 8.5a1.5 1.5 0 1 1-3 0 1.5 1.5 0 1 1 3 0M21 15l-5-5L5 21",
  send:"M21.4 2.6 3 10.1q-1.5.7.1 1.4l7 2.4 2.5 7q.6 1.6 1.3 0Z M10.1 13.9 21 3",
  history:"M3 11a9.2 9.2 0 1 1 1.7 6.4 M3 5.5V11h5.5M12 7.5V12l3.3 2",
  search:"M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 1 1 15 0M16 16l5 5",
  refresh:"M20.5 10A8.7 8.7 0 0 0 5 6.8L3 10m0-5v5h5 M3.5 14A8.7 8.7 0 0 0 19 17.2l2-3.2m0 5v-5h-5",
  trash:"M3 6h18M9 6V3h6v3M5 6l1 13q.1 2 2 2h8q1.9 0 2-2l1-13M10 10v7m4-7v7",
  devices:"M10 17H4q-2 0-2-2V6q0-2 2-2h13q2 0 2 2v1M8 17v3m-2 0h4M15 9h5q2 0 2 2v8q0 2-2 2h-5q-2 0-2-2v-8q0-2 2-2ZM17 18h1",
  plus:"M12 5v14M5 12h14",arrow:"M5 12h14m-6-6 6 6-6 6",
  sliders:"M3 7h3m5 0h10M3 17h10m5 0h3M11 7a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0M18 17a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0",
  info:"M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M12 11v5m0-9v.2",
  desktop:"M4 4h16q2 0 2 2v9q0 2-2 2H4q-2 0-2-2V6q0-2 2-2ZM12 17v4m-4 0h8",
  phone:"M8 2h8q2 0 2 2v16q0 2-2 2H8q-2 0-2-2V4q0-2 2-2ZM11 18.5h2",
  tablet:"M5 4h14q2 0 2 2v12q0 2-2 2H5q-2 0-2-2V6q0-2 2-2ZM11 17h2",
  type:"M4 7V4h16v3M12 4v16m-4 0h8",
  link:"M9 15l6-6M10 7l2-2a5 5 0 0 1 7 7l-2 2M7 10l-2 2a5 5 0 0 0 7 7l2-2",
  resend:"M9 4h9l4 4-4 4M22 8H8a6 6 0 0 0 0 12h9"
};
function icon(name) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg","svg");
  svg.setAttribute("viewBox","0 0 24 24");
  svg.setAttribute("aria-hidden","true");
  svg.classList.add("icon");
  const path = document.createElementNS(svg.namespaceURI,"path");
  path.setAttribute("d",icons[name]);
  if (["pause","play","windows"].includes(name)) {
    path.setAttribute("fill","currentColor");
    path.setAttribute("stroke","none");
  }
  svg.append(path);
  return svg;
}
document.querySelectorAll("[data-icon]").forEach(i => i.replaceWith(icon(i.dataset.icon)));

function el(tag,text="",cls="") {
  const node=document.createElement(tag);
  node.className=cls;
  node.textContent=text;
  return node;
}
function setIcon(button,symbol,title) {
  button.title=title;
  button.setAttribute("aria-label",title);
  button.replaceChildren(icon(symbol));
}

let statusNow, settings, demo, tab="home", page=0, total=0, records=[];
let ended=false, polling=false, activity=true, timer, toastTimer;
let historyRequest=0, peersRequest=0, settingsRequest=0;
const nameOf=id=>settings?.devices?.[id]?.name?.value || id?.slice(0,8) || "未知设备";
const deviceIcon=(os,name)=>os==="windows"?"desktop":/pad|tab|平板/i.test(name)?"tablet":"phone";
const osLabel=os=>os==="windows"?"Windows":os==="android"?"Android":"";
const unit=size=>size<1024 ? size+" B" : size<1048576 ? (size/1024).toFixed(1)+" KB" : (size/1048576).toFixed(1)+" MB";
const byteLength=text=>new Blob([text]).size;
const when=ms=>new Date(ms).toLocaleString("zh-CN",{month:"numeric",day:"numeric",hour:"2-digit",minute:"2-digit"});
function ago(ms) {
  const mins=Math.floor((Date.now()-ms)/60000);
  if (mins<0 || mins>=1440) return when(ms);
  if (!mins) return "刚刚";
  return mins<60 ? mins+" 分钟前" : Math.floor(mins/60)+" 小时前";
}
function toast(text) {
  clearTimeout(toastTimer);
  const host=document.querySelector("dialog[open]")||document.body;
  host.append($("toast"));
  $("toast").textContent=text;
  $("toast").hidden=false;
  toastTimer=setTimeout(()=>$("toast").hidden=true,3400);
}
function finish(title,text) {
  ended=true;
  clearInterval(timer);
  for(const dialog of document.querySelectorAll("dialog[open]")) dialog.close("cancel");
  for(const id of ["setup","scene","dashboard","tabs","controls","loading","toast"]) $(id).hidden=true;
  $("doneTitle").textContent=title;
  $("doneText").textContent=text;
  $("done").hidden=false;
  $("restart").hidden=!demo;
}
function confirmAction(title,text,verb) {
  const box=$("confirm");
  $("confirmTitle").textContent=title;
  $("confirmText").textContent=text;
  $("confirmAction").textContent=verb;
  box.returnValue="cancel";
  box.showModal();
  return new Promise(resolve=>box.addEventListener("close",()=>resolve(box.returnValue==="ok"),{once:true}));
}
document.querySelectorAll(".dismiss").forEach(b=>b.onclick=()=>b.closest("dialog").close());
async function api(path,data,poll=false) {
  if (ended) throw Error("管理页已关闭");
  if (demo) return demo.request(path,data);
  const headers={};
  let body;
  if(data!==undefined) {
    // A dragged File may have been created in another window.
    const png=path==="send-image";
    headers["Content-Type"]=png?"image/png":"application/json";
    body=png?data:JSON.stringify(data);
  }
  if(poll) headers["X-Lanclip-Poll"]="1";
  let res;
  try {
    res=await fetch("/api/"+path,{method:body===undefined?"GET":"POST",headers,body,cache:"no-store"});
  } catch {
    throw Error("无法连接节点，请检查网络后重试");
  }
  if(res.status===404) {
    finish("管理页已关闭","节点仍可同步。请从 Windows 托盘或 Android 应用重新打开管理页。");
    throw Error("管理页未启用");
  }
  const out=await res.json();
  if(!res.ok) throw Error(out.error||"操作失败");
  return out;
}
const action=fn=>async e=>{
  e.preventDefault();
  const node=e.currentTarget;
  const b=node.tagName==="FORM"?node.querySelector("button:not([type=button])"):node;
  if(b?.getAttribute("aria-busy")==="true") return;
  b?.setAttribute("aria-busy","true");
  try {await fn(e)}
  catch(err) {if(!ended) toast(err.message)}
  finally {b?.removeAttribute("aria-busy")}
};
const click=(id,fn)=>$(id).onclick=action(fn);
const submit=(id,fn)=>$(id).onsubmit=action(fn);
function tool(label,symbol,fn,danger=false) {
  const button=el("button","","icon-btn"+(danger?" danger":""));
  setIcon(button,symbol,label);
  button.onclick=action(fn);
  return button;
}
async function copy(text,label) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    // Browsers on plain LAN HTTP may not expose the Async Clipboard API.
    const field=el("textarea");
    field.style.cssText="position:fixed;opacity:0;inset:0;pointer-events:none";
    const prev=document.activeElement;
    document.body.append(field);
    field.value=text;
    field.select();
    let copied=false;
    try {copied=document.execCommand("copy")}
    finally {field.remove();prev?.focus({preventScroll:true})}
    if(!copied) throw Error("浏览器无法复制，请打开预览手动选择内容");
  }
  toast(label+"已复制");
}

let night=false;
function setScene() {
  drawSkyline(night);
  setIcon($("theme"),night?"sun":"moon",night?"切换到落日":"切换到月夜");
}
click("theme",()=>{
  night=!night;
  setScene();
  try {localStorage.setItem("lanclip.scene",night?"night":"sunset")} catch {}
});

// First connection
let mode,randomCode,codeRequest=0;
async function choose(which) {
  const request=++codeRequest;
  mode=which;
  const create=which==="create";
  $("create").setAttribute("aria-pressed",create);
  $("join").setAttribute("aria-pressed",!create);
  $("random").hidden=!create;
  $("pairSubmit").textContent=create?"创建同步组":"加入同步组";
  $("hint").textContent=create?"使用随机端口，或输入 10000–49151 之间的数字。":"请输入另一台设备显示的五位组端口。";
  $("code").value="";
  randomCode=null;
  if(create) {
    const r=await api("random");
    if(request===codeRequest && !$("code").value) $("code").value=randomCode=r.port;
  }
}
click("create",()=>choose("create"));
click("join",()=>choose("join"));
click("random",()=>choose("create"));
submit("pair",async()=>{
  const port=Number($("code").value);
  if(port<10000||port>49151) throw Error("请输入 10000–49151 之间的端口");
  const r=await api("setup",{mode,port,random:port===randomCode});
  finish("已启用同步组 "+r.port,"请在其他设备加入相同端口。管理页已关闭，可从托盘或应用临时启用。");
});

// Live status, group membership and direction
const directions={both:"双向同步",receive:"只接收",send:"只发送"};
const own=()=>settings?.devices?.[statusNow.id]||{};
const globalValue=(key,defaultValue)=>settings?.global?.[key]?.value??defaultValue;
function overview() {
  if(!settings) return;
  const enabled=globalValue("images",true);
  $("direction").textContent=directions[own().direction?.value||"both"];
  $("images").replaceChildren(...(enabled?[icon("check"),"已开启"]:["已关闭"]));
  const limit=globalValue("history_limit",50);
  $("capacity").replaceChildren(String(total),el("span","/ "+limit+" 条"));
  $("usage").max=limit;
  $("usage").value=total;
  updateComposer();
}
function badge(s) {
  const prev=statusNow;
  statusNow=s;
  $("name").textContent=$("name").title=s.name;
  $("platform").textContent=s.platform.toUpperCase();
  if(s.platform!==prev?.platform) $("os").replaceChildren(icon(s.platform==="windows"?"windows":"phone"));
  $("state").classList.remove("lost");
  $("state").classList.toggle("paused",s.paused);
  $("state").textContent=s.paused?"已暂停":"同步中";
  $("online").textContent=s.online;
  $("group").textContent=$("peerPort").textContent=s.port;
  if(prev?.paused!==s.paused || !prev) {
    $("pause").replaceChildren(icon(s.paused?"play":"pause"),s.paused?"恢复同步":"暂停同步");
    updateComposer();
  }
  return prev?.revision!==s.revision || prev?.current?.created_at!==s.current?.created_at;
}
async function loadSettings(poll=false) {
  const request=++settingsRequest;
  const data=await api("settings",undefined,poll);
  if(request!==settingsRequest) return;
  settings=data;
  overview();
}
async function peers(poll=false) {
  const request=++peersRequest;
  const list=await api("peers",undefined,poll);
  if(request!==peersRequest) return;
  const known=new Set([statusNow.id,...list.map(p=>p.id)]);
  for(const [id,f] of Object.entries(settings.devices)) {
    if(!known.has(id)) list.push({id,name:nameOf(id),platform:f.platform?.value});
  }
  list.sort((a,b)=>Number(!!b.online)-Number(!!a.online));
  list.unshift({...statusNow,online:true,local:true});
  const base=$("peers"), rows=[];
  for(const p of list) {
    const row=el("div","","peer"), info=el("div","","body");
    const name=p.name||p.host||nameOf(p.id);
    const kind=deviceIcon(p.platform,name);
    const tile=el("div","","tile "+({desktop:"",phone:"cyan",tablet:"rose"}[kind]));
    tile.append(icon(p.platform?kind:"wifi"));
    const title=el("div","","row");
    title.append(el("strong",name));
    title.title=name;
    if(p.local) title.append(el("span","本机","local"));
    info.append(title,el("small",[osLabel(p.platform),p.local?directions[own().direction?.value||"both"]:p.host].filter(Boolean).join(" · ")));
    if(!p.online && p.last) info.append(el("small","上次在线 "+when(p.last),"last"));
    row.append(tile,info,el("span",p.online?"在线":"离线","presence"+(p.online?"":" offline")));
    rows.push(row);
  }
  if(list.length===1) rows.push(el("div","等待同组设备连接","empty"));
  base.replaceChildren(...rows);
}
click("openAdd",()=>{$("addDialog").showModal()});
click("jumpDevices",async()=>{
  await navigate("home");
  $("devices").focus({preventScroll:true});
  $("devices").scrollIntoView({block:"nearest",behavior:matchMedia("(prefers-reduced-motion: reduce)").matches?"instant":"smooth"});
});
submit("add",async()=>{
  const host=$("host").value.trim();
  if(!/^(?:\d{1,3}\.){3}\d{1,3}$/.test(host) || host.split(".").some(part=>+part>255)) throw Error("请输入有效的 IPv4 地址");
  await api("peers",{host});
  $("host").value="";
  $("addDialog").close();
  toast("已保存地址，正在连接");
  await peers();
});
click("copyPort",()=>copy(String(statusNow.port),"组端口"));
click("rename",()=>{
  $("newName").value=statusNow.name;
  $("nameDialog").showModal();
  $("newName").select();
});
submit("renameForm",async()=>{
  const name=$("newName").value.trim();
  if(!name || byteLength(name)>160) throw Error("名称不能为空，最多 160 字节");
  if(name!==statusNow.name) await api("settings",{devices:{[statusNow.id]:{name}}});
  $("nameDialog").close();
  await syncState();
  toast("已保存设备名称");
});
click("pause",async()=>{
  await api(statusNow.paused?"resume":"pause",{});
  await syncState();
  toast(statusNow.paused?"本机已暂停同步":"本机已恢复同步");
});
click("close",async()=>{
  if(!await confirmAction("关闭管理页？","关闭后，设备仍可同步。要重新管理，请从托盘或应用打开管理页。","确认关闭")) return;
  await api("webui/close",{});
  finish("管理页已关闭","设备仍在运行。需要管理时，请从托盘或应用重新启用。");
});

// Text and staged PNG uploads
let upload=null, uploadURL, sending=false;
function updateComposer() {
  const size=upload?.size??byteLength($("text").value);
  const limit=upload?Math.min(globalValue("image_limit",16777216),globalValue("cache_limit",33554432)):globalValue("text_limit",262144);
  const issue=statusNow?.paused?"本机已暂停同步，恢复后可以发送。":
    own().direction?.value==="receive"?"本机当前只接收，可在同步设置中修改方向。":
    upload&&!globalValue("images",true)?"组内图片同步已关闭。":
    size>limit?"内容超过当前上限 "+unit(limit)+"。":"";
  $("sendHint").hidden=!issue;
  $("sendHint").textContent=issue;
  $("size").textContent=unit(size);
  $("size").classList.toggle("exceeded",size>limit);
  $("submitSend").disabled=sending||!!issue;
  $("pick").disabled=sending||!globalValue("images",true);
  $("removeFile").disabled=sending;
  $("text").readOnly=sending;
}
function attach(file) {
  if(sending) return;
  if(file) {
    if(!globalValue("images",true)) return toast("请在同步设置中开启图片同步");
    if(file.type!=="image/png") return toast("仅支持 PNG 图片");
    if(!file.size || file.size>16777216) return toast("请选择不超过 16 MB 的有效 PNG 图片");
  }
  if(uploadURL) URL.revokeObjectURL(uploadURL);
  upload=file;
  $("text").hidden=$("text").disabled=$("expand").hidden=!!file;
  $("attachment").hidden=!file;
  if(file) {
    $("filename").textContent=file.name||"剪切板图片.png";
    $("dimensions").textContent=$("text").value?"仅发送图片，文本草稿会保留":"PNG 图片";
    uploadURL=URL.createObjectURL(file);
    $("thumbnail").src=uploadURL;
  } else {
    uploadURL=null;
    $("thumbnail").removeAttribute("src");
  }
  updateComposer();
}
$("thumbnail").onerror=()=>{
  if(upload) {attach(null);toast("无法读取 PNG 图片")}
};
$("text").oninput=updateComposer;
click("expand",()=>{
  const expanded=$("text").classList.toggle("expanded");
  $("expand").setAttribute("aria-expanded",expanded);
  setIcon($("expand"),expanded?"shrink":"expand",expanded?"收起输入框":"展开输入框");
  $("text").focus();
});
click("pick",()=>$("file").click());
click("removeFile",()=>{attach(null);$("text").focus()});
$("file").onchange=()=>{
  const f=$("file").files[0];
  $("file").value="";
  if(f) attach(f);
};
$("text").onpaste=e=>{
  const f=e.clipboardData?.files[0];
  if(f) {e.preventDefault();attach(f)}
};
const composer=$("composer");
composer.ondragover=e=>{
  if(!e.dataTransfer.types.includes("Files")) return;
  e.preventDefault();
  composer.classList.add("drag");
};
composer.ondragleave=e=>{if(!composer.contains(e.relatedTarget)) composer.classList.remove("drag")};
composer.ondrop=e=>{
  e.preventDefault();
  composer.classList.remove("drag");
  if(e.dataTransfer.files.length!==1) return toast("一次只能添加一张 PNG 图片");
  attach(e.dataTransfer.files[0]);
};
$("send").onkeydown=e=>{
  if((e.ctrlKey||e.metaKey) && e.key==="Enter" && !e.isComposing) {
    e.preventDefault();
    if(!$("submitSend").disabled) $("send").requestSubmit();
  }
};
function sent(r) {
  const text=r.duplicate?"当前内容已同步，无需重复发送":r.sent?"已提交到 "+r.sent+" 台设备":"已在本地处理，离线设备上线后会自动同步";
  toast(demo?"预览 · "+text:text);
  $("scene").classList.add("sent");
  setTimeout(()=>$("scene").classList.remove("sent"),850);
}
submit("send",async()=>{
  if(sending || $("submitSend").disabled) return;
  sending=true;
  updateComposer();
  try {
    sent(upload?await api("send-image",upload):await api("send",{type:"text",text:$("text").value}));
    if(!upload) $("text").value="";
    sending=false;
    attach(null);
    await historyPage(false,0);
  } finally {
    sending=false;
    updateComposer();
  }
});

// History entries are preview records. Never copy a truncated preview as a full item.
const truncated=item=>item.type==="text" && (
  item.size!==byteLength(item.text) ||
  (item.text.endsWith("…") && Array.from(item.text).length===121)
);
const imagePath=item=>demo?demo.image(item.image_hash):"/api/history/image/"+encodeURIComponent(item.image_hash);
function showItem(item) {
  const photo=item.type==="image";
  $("previewTitle").textContent=photo?"PNG 图片":"文本预览";
  $("large").hidden=!photo;
  $("detailText").hidden=photo;
  if(photo) $("large").src=imagePath(item);
  else $("detailText").textContent=item.text;
  $("previewNote").textContent=truncated(item)?"这里只显示前 120 个字符，重发会使用全文。":
    [nameOf(item.origin_device_id),when(item.created_at),unit(item.size)].join(" · ");
  $("preview").showModal();
}
$("preview").onclose=()=>{$("large").removeAttribute("src");$("detailText").textContent=""};
function renderHistory() {
  const query=$("query").value.toLowerCase().trim(),type=$("type").value;
  const rows=[];
  for(const item of records) {
    const {origin_device_id:id,origin_seq}=item, key={origin_device_id:id,origin_seq};
    const photo=item.type==="image",name=nameOf(id);
    const text=photo?"PNG 图片":item.text;
    if(type!=="all" && item.type!==type) continue;
    if(query && !(text+" "+name).toLowerCase().includes(query)) continue;
    const url=!photo && /^https?:\/\/\S+$/i.test(text);
    const row=el("div","","entry"), info=el("div","","body");
    let tile;
    if(photo) {
      tile=el("button","","tile photo");
      const img=el("img");
      img.alt="查看 PNG";
      img.loading="lazy";
      img.src=imagePath(item);
      tile.append(img);
      tile.onclick=()=>showItem(item);
    } else {
      tile=el("div","","tile"+(url?" url":""));
      tile.append(icon(url?"link":"type"));
    }
    const snippet=el("button",text.replace(/\s*\n\s*/g," "),"snippet"+(url?" url":""));
    snippet.onclick=()=>showItem(item);
    snippet.title=truncated(item)?"查看文本预览（已截断）":"查看内容";
    const meta=el("div","","metadata");
    const time=el("time",ago(item.created_at));
    time.title=when(item.created_at);
    time.dateTime=new Date(item.created_at).toISOString();
    meta.append(icon(deviceIcon(settings.devices[id]?.platform?.value,name)),el("span",name),time,el("small",unit(item.size)));
    info.append(snippet,meta);
    const actions=el("div","","row tools");
    if(!photo && !truncated(item)) actions.append(tool("复制文本","copy",()=>copy(item.text,"文本")));
    actions.append(tool("重发","resend",async()=>{
      sent(await api("resend",key));
      await historyPage(false,0);
    }),tool("删除","trash",async()=>{
      if(!await confirmAction("删除这条记录？","其他组内设备也会删除这条记录。此操作无法撤销。","删除记录")) return;
      await api("history/delete",key);
      await historyPage();
      toast("记录已删除");
    },true));
    row.append(tile,info,actions);
    rows.push(row);
  }
  if(!rows.length) {
    const empty=el("div","","empty");
    empty.append(icon(total?"search":"clipboard"),total?"本页没有匹配的内容":"还没有同步记录");
    if(!total) empty.append(el("small","发送或接收后，文本和图片会显示在这里"));
    rows.push(empty);
  }
  $("history").replaceChildren(...rows);
}
async function historyPage(poll=false,target=page) {
  const request=++historyRequest;
  const r=await api("history?page="+target,undefined,poll);
  if(request!==historyRequest) return;
  const pages=Math.max(1,Math.ceil(r.total/20));
  if(target>=pages) return historyPage(poll,pages-1);
  page=target;
  records=r.items;
  total=r.total;
  $("count").textContent=total;
  $("clear").disabled=!total;
  $("pager").hidden=pages<=1;
  $("page").textContent=(page+1)+" / "+pages;
  $("prev").disabled=!page;
  $("next").disabled=page+1>=pages;
  renderHistory();
  overview();
}
click("prev",()=>historyPage(false,Math.max(0,page-1)));
click("next",()=>historyPage(false,page+1));
click("reload",async()=>{await historyPage();toast("历史已刷新")});
click("clear",async()=>{
  if(!await confirmAction("清空同步历史？","所有组内设备的历史记录和图片都会被清空。此操作无法撤销。","清空历史")) return;
  await api("clear",{});
  await historyPage(false,0);
  toast("已清空同步历史");
});
$("query").oninput=$("type").onchange=renderHistory;
click("filter",()=>{
  const open=$("filters").hidden;
  $("filters").hidden=!open;
  $("filter").setAttribute("aria-expanded",open);
  if(open) $("query").focus();
  else {
    $("type").value="all";
    $("query").value="";
    renderHistory();
  }
});

// Settings are versioned independently per field on both platforms.
const globalFields=[
  ["images","同步图片",true],["text_limit","文本上限（字节）",262144,262144],
  ["image_limit","图片上限（字节）",16777216,16777216],
  ["history_limit","历史保留条数",50,1000],["cache_limit","图片缓存（字节）",33554432,536870912]
];
function fields(id,defs,data) {
  const root=$(id).querySelector(".fields");
  root.replaceChildren();
  for(const [key,label,fallback,options] of defs) {
    const value=data[key]?.value??fallback;
    const line=el("label",label,"field"), input=el(typeof options==="object"?"select":"input");
    if(input.tagName==="SELECT") {
      for(const [v,n] of Object.entries(options)) input.add(new Option(n,v));
      input.value=value;
    } else if(typeof fallback==="boolean") {
      input.type="checkbox";
      input.checked=value;
    } else {
      input.required=true;
      if(typeof fallback==="number") {
        input.type="number";
        input.min=1;
        input.max=options;
      }
      input.value=value;
    }
    input.name=key;
    input.dataset.start=JSON.stringify(value);
    line.append(input);
    root.append(line);
  }
}
function deviceForm() {
  const data=settings.devices[$("select").value]||{}, win=data.platform?.value==="windows";
  const defs=[
    ["name","设备名称",""],["paused","暂停同步",false],["direction","同步方向","both",directions],
    ["web_minutes","管理页超时（分钟）",10,1440],["startup","开机自启",win]
  ];
  if(win) defs.push(["tray_notify","托盘通知",true]);
  else defs.push(["buttons","通知栏按钮",true],["tile","点击快捷磁贴","send",{send:"发送剪切板",open:"打开应用"}]);
  fields("device",defs,data);
}
$("select").onchange=deviceForm;
function configure() {
  $("newPort").value=statusNow.port;
  fields("global",globalFields,settings.global);
  const sel=$("select"),old=sel.value;
  sel.replaceChildren();
  for(const [id,f] of Object.entries(settings.devices)) {
    sel.add(new Option(nameOf(id)+" · "+osLabel(f.platform?.value)+(id===statusNow.id?"（本机）":""),id));
  }
  sel.value=settings.devices[old]?old:statusNow.id;
  deviceForm();
}
for(const form of ["global","device"]) submit(form,async()=>{
  const diff={};
  for(const input of $(form).querySelectorAll(".field [name]")) {
    const v=input.type==="checkbox"?input.checked:input.type==="number"?Number(input.value):input.value.trim();
    if(input.name==="name" && (!v || byteLength(v)>160)) throw Error("名称不能为空，最多 160 字节");
    if(input.dataset.start!==JSON.stringify(v)) diff[input.name]=v;
  }
  if(!Object.keys(diff).length) return toast("没有更改");
  await api("settings",form==="global"?{global:diff}:{devices:{[$("select").value]:diff}});
  await syncState(form);
  toast(demo?"预览设置已更新":"已保存，将同步到组内设备");
});
submit("port",async()=>{
  const port=Number($("newPort").value);
  if(port===statusNow.port) return toast("已在此同步组中");
  if(!await confirmAction("切换到 "+port+"？","其他设备也须手动改为相同端口。切换后管理页将关闭。","切换同步组")) return;
  await api("port",{port});
  finish("已切换到 "+port,"请在其他设备修改组端口。需要管理时，请从托盘或应用重新打开管理页。");
});
async function logs() {
  $("logText").textContent=(await api("logs")).text||"暂无警告或错误";
}
click("refreshLogs",async()=>{await logs();toast("日志已刷新")});

async function syncState(saved) {
  badge(await api("status"));
  await loadSettings();
  if(tab==="home") await Promise.all([peers(),historyPage()]);
  if(tab==="settings") {
    if(saved==="global") fields("global",globalFields,settings.global);
    else if(saved==="device") configureDevice();
    else if($("select").value===statusNow.id) {
      for(const name of ["name","paused"]) {
        const field=$("device").elements.namedItem(name);
        if(!field) continue;
        const value=statusNow[name];
        if(name==="name") field.value=value;
        else field.checked=value;
        field.dataset.start=JSON.stringify(value);
      }
      updateOption();
    }
  }
}
function updateOption() {
  const s=$("select");
  if(!s.selectedOptions.length) return;
  const os=settings.devices[s.value]?.platform?.value;
  s.selectedOptions[0].text=nameOf(s.value)+" · "+osLabel(os)+(s.value===statusNow.id?"（本机）":"");
}
function configureDevice() {updateOption();deviceForm()}

async function navigate(next) {
  if(next===tab) return;
  tab=next;
  for(const b of $("tabs").querySelectorAll("button")) {
    const active=b.dataset.page===tab;
    if(active) b.setAttribute("aria-current","page");
    else b.removeAttribute("aria-current");
    $(b.dataset.page).hidden=!active;
  }
  window.scrollTo(0,0);
  if(next==="logs") return logs();
  if(next==="home") return syncState();
  configure();
  await loadSettings();
  if(tab==="settings" && !document.activeElement.closest("#settings")) configure();
}
for(const b of $("tabs").querySelectorAll("button")) b.onclick=action(()=>navigate(b.dataset.page));
click("editSettings",()=>navigate("settings"));

for(const event of ["pointerdown","keydown","scroll","input"]) {
  document.addEventListener(event,()=>activity=true,{passive:true});
}
async function refresh() {
  if(ended||!statusNow||polling||document.hidden) return;
  polling=true;
  try {
    const poll=!activity;
    activity=false;
    const changed=badge(await api("status",undefined,poll));
    if(tab==="home") {
      if(changed) await loadSettings(true);
      await peers(true);
      if(changed) await historyPage(true);
      else $("history").querySelectorAll("time").forEach(t=>t.textContent=ago(Date.parse(t.dateTime)));
    }
  } catch {
    if(!ended) {
      $("state").classList.add("lost");
      $("state").textContent="连接中断";
    }
  } finally {polling=false}
}

async function start() {
  try {
    // The actual LAN servers only serve the dashboard at "/". A directly
    // opened local document uses an isolated, ephemeral preview instead.
    if(location.protocol==="file:" || location.pathname.endsWith("/index.html") || window.createPreview) {
      if(!window.createPreview) await new Promise((resolve,reject)=>{
        const script=document.createElement("script");
        script.onload=resolve;
        script.onerror=()=>reject(Error("无法加载预览数据"));
        script.src="../preview/demo.js";
        document.head.append(script);
      });
      demo=window.createPreview();
      $("demoTag").hidden=false;
      $("footnote").textContent="预览模式 · 仅使用示例数据，刷新后重置";
      document.title="LanClip · 交互预览";
    }
    const s=await api("status");
    try {night=localStorage.getItem("lanclip.scene")==="night"} catch {}
    setScene();
    if(s.setup) {
      $("setup").hidden=$("intro").hidden=false;
      $("conflict").textContent=s.conflict||"";
      await choose(s.conflict?"join":"create");
      if(s.conflict) $("code").value=s.port;
    } else {
      badge(s);
      await loadSettings();
      await Promise.all([peers(),historyPage()]);
      for(const id of ["dashboard","identity","tabs","controls"]) $(id).hidden=false;
      activity=false;
      timer=setInterval(refresh,4000);
      document.addEventListener("visibilitychange",refresh);
    }
    $("scene").hidden=false;
    $("loading").hidden=true;
  } catch(err) {
    if(ended) return;
    $("loading").querySelector(".spinner").hidden=true;
    $("loading").querySelector("p").textContent=err.message||"无法连接节点，请从托盘或应用重新启用管理页。";
    $("retry").hidden=false;
  }
}
click("retry",()=>location.reload());
click("restart",()=>{location.hash="";location.reload()});
start();
