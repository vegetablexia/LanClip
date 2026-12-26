package dev.lanclip

import android.content.Context
import android.os.Build
import android.os.SystemClock
import android.util.Base64
import org.json.JSONArray
import org.json.JSONObject
import java.io.*
import java.net.*
import java.util.concurrent.*
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import kotlin.random.Random

internal const val PORT_RANGE_MSG="请输入 10000–49151 的端口"
internal fun validHost(s:String):Boolean {
    val parts=s.split(".")
    return parts.size==4 && parts.all{it.length in 1..3 && it.all{ch->ch in '0'..'9'} && (it.toIntOrNull()?:256) in 0..255} && parts.first().toInt() in 1..223
}
internal class Bindings(val port:Int):Closeable {
    val tcp=ServerSocket()
    val udp=DatagramSocket(null)
    init {
        require(port in 10000..49151){PORT_RANGE_MSG}
        try{
            // Allow rapid restarts while old accepted connections remain in TIME_WAIT.
            // An active listener still prevents binding the same TCP endpoint.
            tcp.reuseAddress=true
            tcp.bind(InetSocketAddress("0.0.0.0",port))
            udp.reuseAddress=false;udp.broadcast=true
            udp.bind(InetSocketAddress("0.0.0.0",port))
        }catch(e:Exception){close();error("端口 $port 已被占用或不可用，请检查 TCP 和 UDP")}
    }
    override fun close(){tcp.close();udp.close()}
}
internal class Delivery(val channels:Int, val duplicate:Boolean=false) {
    val successes=AtomicInteger()
    private val latch=CountDownLatch(channels)
    fun complete(ok:Boolean){if(ok)successes.incrementAndGet();latch.countDown()}
    fun feedback():String {
        if(duplicate)return "当前内容已同步，无需重复发送"
        if(channels==0)return "暂无可接收设备，已加入本地历史等待补同步"
        latch.await(5,TimeUnit.SECONDS)
        val n=successes.get()
        return if(n==0)"已保存，尚未收到确认，将自动补同步" else "已发送到 $n 台设备"
    }
}
internal class Node(val context:Context) {
    private val base=context.filesDir
    private val config=File(base,"config.json")
    private val cfg=load(config)
    val id=cfg.optString("id").ifEmpty{newId().also{cfg.put("id",it);save(config,cfg)}}
    val name=Build.MODEL.ifBlank{"Android"}
    @Volatile var port=cfg.optInt("port")
        private set
    @Volatile var errorText=""
    @Volatile var group:Group?=null
        private set
    @Volatile var onChange:()->Unit={}
    @Volatile var write:(JSONObject)->Unit={}
    @Volatile var screen=true
    private val logFile=File(base,"lanclip.log")
    private val logLock=Any()
    fun warn(text:String){
        synchronized(logLock){
            runCatching{
                if(logFile.length()>=256*1024)logFile.renameTo(File(base,"lanclip.log.1"))
                logFile.appendText(java.util.Date().toString()+" "+text.take(1024)+"\n")
            }
        }
    }
    fun logs()=synchronized(logLock){if(logFile.isFile)logFile.readText().takeLast(32000) else ""}
    fun randomPort():Int {
        repeat(128){
            val p=Random.nextInt(10000,49152)
            if(runCatching{Bindings(p).use{}}.isSuccess)return p
        }
        error("没有可用端口")
    }
    @Synchronized fun start(){
        if(group==null&&port!=0)runCatching{configure(port)}.onFailure{errorText=it.message?:"启动失败";warn(errorText);onChange()}
    }
    @Synchronized fun configure(p:Int) {
        if(group!=null&&port==p)return
        val bindings=Bindings(p)
        try{
            val ledger=Ledger(File(base,"groups/$p"),id,name,::warn)
            val next=Group(this,ledger,bindings)
            if(p!=port)save(config,cfg.copy().put("port",p))
            group?.close()
            port=p;group=next;errorText=""
            next.start()
            onChange()
        }catch(e:Exception){bindings.close();throw e}
    }
    @Synchronized fun stop(){group?.close();group=null}
    fun current()=checkNotNull(group){"节点未运行，请先配置端口"}
}

private class Peer(val host:String) {
    var id=""
    var platform=""
    var last=0L
    var online=false
    var ready=false
    var retry=0L
    var failures=0
    var running=false
    var sync=false
    var offer=false
    var settings=false
    val q=ArrayDeque<Pair<JSONObject,Delivery>>()
    fun discard(){while(q.isNotEmpty())q.removeFirst().second.complete(false)}
}
internal class Group(val node:Node,val db:Ledger, private val sockets:Bindings):Closeable {
    private val peers=mutableMapOf<String,Peer>()
    private val timer=ScheduledThreadPoolExecutor(1).apply{removeOnCancelPolicy=true}
    private val workers=ThreadPoolExecutor(0,2,30L,TimeUnit.SECONDS,LinkedBlockingQueue()).apply{corePoolSize=2;allowCoreThreadTimeOut(true)}
    private val server=HttpServer(this,sockets.tcp)
    private var tickTask:ScheduledFuture<*>?=null
    private var saveTask:ScheduledFuture<*>?=null
    private var webUntil=0L
    private val began=now()
    private var announceAt=0L
    private var fallback=began+300000
    private val udp=sockets.udp
    val id=node.id
    val port=sockets.port
    @Volatile var closed=false
    @Volatile var revision=0L
    @Synchronized fun start(){
        server.start()
        thread(name="lanclip-udp",isDaemon=true){receive()}
        for(i in 0 until db.manual.length())add(db.manual.getString(i))
        schedule(0)
    }
    @Synchronized override fun close(){
        if(closed)return
        closed=true;sockets.close();server.close()
        timer.shutdownNow();workers.shutdownNow()
        runCatching{db.flush(true)}.onFailure{node.warn(it.toString())}
    }
    @Synchronized fun status()=obj("id" to id,"platform" to "android","name" to db.own.field("name",node.name),"port" to port,
        "online" to peers.values.count{it.online},"paused" to db.own.flag("paused",false),"web" to web(),
        "startup" to db.own.flag("startup",false),"buttons" to db.own.flag("buttons",true),"revision" to revision,
        "current" to db.latest.copy())
    @Synchronized fun peerList()=JSONArray(peers.values.map{p->obj("id" to p.id,"host" to p.host,
        "ready" to p.ready,"name" to db.devices.optJSONObject(p.id)?.field("name",p.host),"platform" to p.platform,"last" to p.last,"online" to p.online)})
    @Synchronized fun web()=!closed && SystemClock.elapsedRealtime()<webUntil
    @Synchronized fun enable(open:Boolean=true){webUntil=if(open)SystemClock.elapsedRealtime()+db.own.num("web_minutes",10)*60000L else 0L}
    @Synchronized fun settings()=db.settings.copy()
    @Synchronized fun history(page:Int)=db.history(page)
    @Synchronized fun find(k:JSONObject)=db.find(k)
    @Synchronized fun receiving()=!closed&&db.own.canReceive()
    @Synchronized fun sending()=!closed&&db.own.canSend()
    @Synchronized fun limit()=minOf(db.global.num("image_limit",MAX_IMAGE),db.global.num("cache_limit",32*1024*1024))
    @Synchronized fun patch(doc:JSONObject,from:String=""){
        check(!closed)
        if(db.merge(doc,from.isEmpty())){
            if(web())enable()
            dirty();revision++;node.onChange()
            for(p in peers.values.filter{it.online}){
                if(p.id!=from)p.settings=true
                p.sync=true;launch(p)
            }
        }
    }
    fun local(key:String,value:Any)=patch(obj("devices" to obj(id to obj(key to value))))
    @Synchronized private fun dirty(){
        if(!closed && db.dirty && saveTask==null)saveTask=timer.schedule({
            synchronized(this){
                saveTask=null
                if(!closed)runCatching{db.flush()}.onFailure{node.warn(it.toString())}
            }
        },180,TimeUnit.MILLISECONDS)
    }
    fun text(s:String):Delivery {
        val b=s.toByteArray()
        require(b.isNotEmpty()&&b.size<=MAX_TEXT){"文本为空或超过 256 KB"}
        return accept(obj("type" to "text","mime_type" to "text/plain","size" to b.size,"text" to s,"hash" to sha(b)))
    }
    fun image(src:InputStream,record:JSONObject?=null,from:String=""):Delivery {
        val (tmp,actual)=db.stage(src,limit())
        try {
            if(record!=null)require(actual.getString("hash")==record.optString("hash")&&actual.getInt("size")==record.optInt("size")){"PNG 哈希校验失败"}
            return accept(record?:actual,tmp,from)
        }finally{tmp.delete()}
    }
    fun remove(k:JSONObject?=null)=accept(obj("type" to "tombstone","target" to k?.identity()),force=true)
    fun resend(k:JSONObject)=accept(find(k),force=true)
    @Synchronized fun accept(r:JSONObject,tmp:File?=null,from:String="",force:Boolean=false,realTime:Boolean=true):Delivery{
        check(!closed)
        val previous=db.latest.optString("hash")
        val kept=db.accept(r,tmp,from.isEmpty(),force)
        dirty()
        if(!kept)return Delivery(0, duplicate=true)
        if(from.isEmpty())db.flush() // Finish a user-initiated send durably before reporting success.
        revision++
        if(from.isNotEmpty()&&realTime&&db.latest.key()==r.key()&&(previous!=r.optString("hash")||r.optBoolean("resend")))node.write(r)
        if(realTime&&sending())for(p in peers.values){
            if((p.online||p.running)&&!p.ready&&p.id!=from){
                p.sync=true;p.offer=true;launch(p)
            }
        }
        val targets=if(realTime&&sending())peers.values.filter{it.online&&it.ready&&it.id!=from&&db.devices.optJSONObject(it.id)?.canReceive()!=false} else emptyList()
        val delivery=Delivery(targets.size)
        for(p in targets){
            if(p.q.size<8)p.q.addLast(r to delivery)else{p.offer=true;p.sync=true;delivery.complete(false)}
            launch(p)
        }
        return delivery
    }
    @Synchronized fun batch(request:JSONObject)=db.batch(request)
    private fun peer(host:String)=peers.getOrPut(host){Peer(host)}
    private fun manual(host:String)=(0 until db.manual.length()).any{db.manual.optString(it)==host}
    private fun remember(host:String){if(!manual(host)){db.manual.put(host);db.dirty=true;dirty()}}
    @Synchronized fun add(host:String){
        require(validHost(host)){"请输入 IPv4 地址，不含端口"}
        remember(host);val p=peer(host);p.sync=true;p.offer=true;launch(p)
    }
    @Synchronized fun observe(host:String,other:String,platform:String="",remember:Boolean=false,pull:Boolean=false):Boolean {
        if(closed||other==id||!idPattern.matches(other)||!validHost(host))return false
        // ADB and some VPNs expose the same peer through two interfaces.
        // Prefer the verified reachable endpoint for this ID.
        if(peers.values.any { it.id==other && it.ready && it.online && it.host!=host } && !manual(host))return false
        if(remember&&!host.startsWith("127."))remember(host)
        val p=peer(host)
        val fresh=!p.online||p.id!=other
        if(p.id!=other){p.ready=false;p.discard()}
        p.id=other;p.online=true;p.last=now();p.retry=0L;p.failures=0
        if(platform.isNotBlank())p.platform=platform
        if(fresh)node.onChange()
        if(fresh||pull){p.sync=true;launch(p)}
        return fresh
    }
    @Synchronized fun announcement()=obj("app" to APP,"id" to id,"platform" to "android",
        "summary" to db.versions.summary(),"settings_version" to db.settings.getString("version"))
    private fun announce(host:String){
        val bytes=announcement().toString().toByteArray()
        udp.send(DatagramPacket(bytes,bytes.size,InetAddress.getByName(host),port))
    }
    private fun receive(){
        val buf=ByteArray(2048)
        while(!closed)try{
            val packet=DatagramPacket(buf,buf.size);udp.receive(packet)
            if(packet.port!=port)continue
            val msg=JSONObject(String(buf,0,packet.length,Charsets.UTF_8))
            if(msg.optString("app")!=APP||msg.optString("id")==id)continue
            val ip=packet.address.hostAddress?:continue
            val diff=synchronized(this){msg.optString("summary")!=db.versions.summary() || msg.optString("settings_version")!=db.settings.optString("version") || db.state.sub("extra").length()>0}
            if(observe(ip,msg.optString("id"),msg.optString("platform"),pull=diff))announce(ip)
        }catch(_:Exception){if(udp.isClosed)return}
    }
    @Synchronized fun refresh(){
        if(closed)return
        announceAt=0L;fallback=0L;schedule(0)
    }
    private fun schedule(ms:Long){
        if(closed)return
        tickTask?.cancel(false);tickTask=timer.schedule({tick()},maxOf(0,ms),TimeUnit.MILLISECONDS)
    }
    @Synchronized private fun tick(){
        if(closed)return
        val at=now()
        if(at>=announceAt){
            runCatching{announce("255.255.255.255")}
            announceAt=at+when{!node.screen->180000;at-began<60000->3000;else->60000}
        }
        val due=at>=fallback
        if(due)fallback=at+if(node.screen)300000 else 900000
        var next=minOf(fallback,announceAt)
        for(p in peers.values){
            if(p.online&&at-p.last>185000){p.online=false;p.ready=false;p.discard();p.retry=at;node.onChange()}
            if(p.retry in 1..at || due&&p.online){
                p.retry=0;p.sync=true;launch(p)
            }
            if(p.retry>0)next=minOf(next,p.retry)
        }
        schedule(next-now())
    }
    private fun launch(p:Peer){
        if(p.running||closed)return
        p.running=true
        workers.execute{worker(p)}
    }
    private fun worker(p:Peer){
        while(!closed){
            var send:Pair<JSONObject,Delivery>?=null
            var offer=false
            val op=synchronized(this){
                when{
                    p.settings->{p.settings=false;"settings"}
                    p.sync->{p.sync=false;offer=p.offer;p.offer=false;"sync"}
                    p.q.isNotEmpty()->{send=p.q.removeFirst();"push"}
                    else->{p.running=false;return}
                }
            }
            try{
                when(op){
                    "settings"->post(p.host,"settings",obj("settings" to settings()))
                    "sync"->pull(p.host,offer)
                    else->{
                        val (r,d)=checkNotNull(send)
                        val allowed=synchronized(this){p.online&&sending()&&db.devices.optJSONObject(p.id)?.canReceive()!=false}
                        if(allowed)push(p.host,r)
                        d.complete(allowed)
                    }
                }
            }catch(e:Exception){
                send?.second?.complete(false)
                synchronized(this){
                    if(closed)return
                    p.discard();p.settings=false
                    if(op!="sync"){p.sync=true;p.offer=true}
                    else{
                        if(p.failures==0 && manual(p.host))node.warn("连接 ${p.host} 失败，将自动重试 ${e.message}")
                        if(p.online){p.online=false;node.onChange()}
                        p.ready=false;p.sync=false;p.running=false
                        val ms=minOf(240000,2000 shl minOf(p.failures++,7))
                        p.retry=now()+ms+Random.nextInt(ms/4)
                        schedule(0);return
                    }
                }
            }
        }
    }
    private fun connect(host:String,path:String,method:String):HttpURLConnection {
        val url=URL("http://$host:$port/peer/$path")
        return (url.openConnection(Proxy.NO_PROXY) as HttpURLConnection).apply{
            connectTimeout=3000;readTimeout=35000;requestMethod=method
            instanceFollowRedirects=false;useCaches=false
            setRequestProperty("X-Lanclip-App",APP);setRequestProperty("X-Lanclip-From",id)
            setRequestProperty("Accept-Encoding","identity")
        }
    }
    private fun response(c:HttpURLConnection):JSONObject {
        check(c.responseCode==200){"HTTP ${c.responseCode}"}
        require(c.contentLength<=MAX_BATCH)
        val out=c.inputStream.bufferedReader().use{reader->
            val body=StringBuilder()
            val buf=CharArray(8192)
            while(true){
                val n=reader.read(buf)
                if(n<0)break
                require(body.length+n<=MAX_BATCH)
                body.append(buf,0,n)
            }
            JSONObject(body.toString())
        }
        require(out.optString("app")==APP&&idPattern.matches(out.optString("from"))&&out.optString("from")!=id){"节点标识错误"}
        return out
    }
    private fun post(host:String,path:String,json:JSONObject):JSONObject {
        val c=connect(host,path,"POST")
        val b=json.put("app",APP).put("from",id).put("platform","android").toString().toByteArray()
        c.doOutput=true;c.setFixedLengthStreamingMode(b.size);c.setRequestProperty("Content-Type","application/json")
        c.outputStream.use{it.write(b)}
        return response(c)
    }
    private fun push(host:String,r:JSONObject){
        if(r.has(IMAGE)){
            val h=r.getString(IMAGE)
            val head=connect(host,"image/$h","HEAD")
            val known=head.responseCode==200
            if(known)head.inputStream.close() else head.errorStream?.close()
            if(!known){
                val c=connect(host,"push-image","POST")
                c.doOutput=true;c.setFixedLengthStreamingMode(r.getInt("size"))
                c.setRequestProperty("Content-Type","image/png")
                c.setRequestProperty("X-Lanclip-Record",Base64.encodeToString(r.toString().toByteArray(),Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING))
                c.outputStream.use{out->db.image(h).inputStream().use{it.copyTo(out,32768)}}
                response(c);return
            }
        }
        post(host,"push",obj("records" to JSONArray().put(r)))
    }
    private fun pull(host:String,offer:Boolean){
        val cursor=synchronized(this){db.through.copy()}
        val (previous,previousHash)=synchronized(this){db.latest.key() to db.latest.optString("hash")}
        var newest:JSONObject?=null
        var finished=false
        try{
            for(page in 0 until 4096){
                val doc=settings()
                val req=obj("versions" to cursor,"settings_version" to doc.getString("version"),"manual" to synchronized(this){manual(host)},"offer" to (offer&&page==0),"skip" to !receiving())
                if(page==0 && (offer||synchronized(this){peers[host]?.ready!=true}))req.put("settings",doc)
                val out=post(host,"sync",req)
                val from=out.getString("from")
                out.optJSONObject("settings")?.let{patch(it,from)}
                observe(host,from,out.optString("platform"))
                if(req.optBoolean("skip")||out.optBoolean("skip")||!receiving()){finished=true;return}
                var progress=false
                for(r in out.optJSONArray("records")?.items().orEmpty()){
                    db.validate(r)
                    var tmp:File?=null
                    try{
                        if(r.has(IMAGE)&&synchronized(this){!db.seen(r)&&!db.deleted(r)&&db.allowed(r)&&!db.image(r.getString(IMAGE)).exists()}){
                            val conn=connect(host,"image/"+r.getString(IMAGE),"GET")
                            check(conn.responseCode==200)
                            val (file,meta)=conn.inputStream.use{db.stage(it,r.getInt("size"))}
                            tmp=file;require(meta.getString(IMAGE)==r.getString(IMAGE)&&file.length()==r.getLong("size"))
                        }
                        accept(r,tmp,from,realTime=false)
                    }finally{tmp?.delete()}
                    if(r.getLong(SEQ)>cursor.optLong(r.getString(ORIGIN))){progress=true;cursor.put(r.getString(ORIGIN),r.getLong(SEQ))}
                    if(r.optString("type")!="tombstone"&&r.newer(newest?:obj()))newest=r
                }
                if(!out.optBoolean("more")){
                    synchronized(this){
                        val vector=out.optJSONObject("through")?:obj()
                        for(origin in vector.keys())if(origin!=id&&idPattern.matches(origin))db.seal(origin,vector.getLong(origin))
                        finished=true
                        dirty()
                    }
                    return
                }
                check(progress){"无效分页"}
            }
        }finally{
            synchronized(this){
                if(finished){
                    val p=peer(host)
                    if(!p.ready && db.versions.optLong(id)>cursor.optLong(id)){p.offer=true;p.sync=true}
                    p.ready=true
                }
                newest?.let{
                    if(receiving() && it.key()!=previous && it.key()==db.latest.key() && !db.deleted(it) &&
                        (it.optString("hash")!=previousHash || it.optBoolean("resend")))node.write(it)
                }
            }
        }
    }
}
