// Preview-only transport. No LAN, OS clipboard reads or persisted clipboard data.
window.createPreview = function createPreview() {
  const device=(name,platform)=>({name:{value:name},platform:{value:platform}});
  const devices={
    local:device("Studio-PC","windows"),
    phone:device("Xiaomi 14 Pro","android"),
    tablet:device("Galaxy Tab S8","android")
  };
  const global={};
  const peers=[
    {id:"phone",host:"192.168.1.12",online:true},
    {id:"tablet",host:"192.168.1.18",online:true}
  ];
  const media=new Map();
  let sequence=0, revision=1, port=25775, records=[];
  const makeKey=()=>++sequence;
  const now=Date.now();
  const bytes=text=>new Blob([text]).size;
  function record(id,minutes,content) {
    return {origin_device_id:id,origin_seq:makeKey(),created_at:now-minutes*60000,...content};
  }
  function text(id,minutes,value) {
    return record(id,minutes,{type:"text",text:value,size:bytes(value)});
  }

  // Original thumbnail used in the sample history.
  const canvas=document.createElement("canvas");
  canvas.width=720;
  canvas.height=400;
  const ctx=canvas.getContext("2d");
  const sky=ctx.createLinearGradient(0,0,0,330);
  ["#342377","#9755da","#ff9989","#ffdaab"].forEach((c,i)=>sky.addColorStop(i/3,c));
  ctx.fillStyle=sky;
  ctx.fillRect(0,0,720,400);
  ctx.fillStyle="#fff2be";
  ctx.beginPath();ctx.arc(430,180,82,0,Math.PI*2);ctx.fill();
  for(let x=0;x<240;x++) ctx.fillRect(x*97%720,x*x*29%160,1,1);
  ["#a43f8c","#652d87","#331e69","#16143f"].forEach((c,i)=>{
    ctx.fillStyle=c;
    for(let x=0;x<720;x+=2) {
      const y=260+i*37-95*Math.abs(Math.cos(x/270+i*.35))+18*Math.sin(x/43+i*3)+6*Math.cos(x/10+i)+2*Math.sin(x);
      ctx.fillRect(x,Math.round(y),2,400);
    }
  });
  const landscape=canvas.toDataURL("image/png");
  media.set("mountains",landscape);
  records=[
    text("phone",2,"周五下午 3 点，星云会议室，一起过一下新版交互稿。"),
    text("local",8,"https://developer.android.com/design/ui/mobile"),
    record("tablet",16,{type:"image",image_hash:"mountains",size:atob(landscape.split(",")[1]).length}),
    text("local",28,"#A78BFA  ·  #64E6CF  ·  #171622"),
    text("phone",47,"出行清单：降噪耳机、充电器、转接线、相机"),
    text("tablet",92,"🌙  Midnight City"),
    text("local",123,"git status --short"),
    text("phone",187,"https://go.dev/doc/"),
    text("local",280,"图片导出为 PNG，保留透明背景。"),
    text("tablet",570,"LanClip · 局域网剪切板")
  ];

  function trim() {
    records=records.slice(0,global.history_limit?.value??50);
    for(const [key,url] of media) {
      if(!records.some(item=>item.image_hash===key)) {
        if(url.startsWith("blob:")) URL.revokeObjectURL(url);
        media.delete(key);
      }
    }
  }
  function send(content,force=false) {
    if(devices.local.paused?.value || devices.local.direction?.value==="receive") throw Error("同步已暂停或方向不允许");
    if(content.type==="image"&&global.images?.value===false) throw Error("图片同步已关闭");
    if(!force && content.type==="text" && content.text===records[0]?.text) return {duplicate:true};
    records.unshift(record("local",0,content));
    trim();
    revision++;
    return {sent:peers.filter(p=>p.online).length};
  }
  function patch(target,changes) {
    for(const [k,value] of Object.entries(changes)) target[k]={value};
  }
  async function request(path,data) {
    const [route,params]=path.split("?");
    const match=item=>item.origin_device_id===data.origin_device_id && item.origin_seq===data.origin_seq;
    switch(route) {
      case "status":
        return {setup:location.hash==="#setup",id:"local",name:devices.local.name.value,platform:"windows",port,
          revision,paused:devices.local.paused?.value??false,online:peers.filter(p=>p.online).length};
      case "peers":
        if(data) {
          if(!peers.some(p=>p.host===data.host)) peers.push({host:data.host,online:false});
          return {};
        }
        return peers.map(p=>({...p,name:devices[p.id]?.name.value,platform:devices[p.id]?.platform.value}));
      case "history": {
        const start=Number(new URLSearchParams(params).get("page"))*20;
        return {total:records.length,items:records.slice(start,start+20).map(item=>{
          if(item.type!=="text"||Array.from(item.text).length<=120) return item;
          return {...item,text:Array.from(item.text).slice(0,120).join("")+"…"};
        })};
      }
      case "send":return send({...data,size:bytes(data.text)});
      case "send-image": {
        const key=String(makeKey());
        media.set(key,URL.createObjectURL(data));
        return send({type:"image",image_hash:key,size:data.size});
      }
      case "resend": {
        const item=records.find(match);
        if(!item) throw Error("记录已不存在");
        const {type,text,image_hash,size}=item;
        return send({type,text,image_hash,size},true);
      }
      case "history/delete":records=records.filter(item=>!match(item));break;
      case "clear":records=[];break;
      case "settings":
        if(!data) return {devices,global};
        if(data.global) patch(global,data.global);
        for(const [id,changes] of Object.entries(data.devices||{})) patch(devices[id],changes);
        break;
      case "pause":case "resume":devices.local.paused={value:route==="pause"};break;
      case "port":case "setup":port=data.port;return {port};
      case "random":return {port:Math.floor(Math.random()*39152)+10000};
      case "logs":return {text:""};
      case "webui/close":return {};
      default:throw Error("未提供此预览操作");
    }
    trim();
    revision++;
    return {ok:true};
  }
  return {request,image:key=>media.get(key)};
};
