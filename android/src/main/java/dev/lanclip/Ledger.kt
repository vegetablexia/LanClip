package dev.lanclip

import android.graphics.BitmapFactory
import android.util.AtomicFile
import org.json.JSONArray
import org.json.JSONObject
import java.io.*
import java.security.MessageDigest
import java.util.UUID

internal const val MAX_TEXT = 256 * 1024
internal const val MAX_IMAGE = 16 * 1024 * 1024
internal const val MAX_BATCH = 24 * 1024 * 1024
internal const val APP = "lanclip"
internal const val ORIGIN = "origin_device_id"
internal const val SEQ = "origin_seq"
internal const val AT = "created_at"
internal const val IMAGE = "image_hash"
internal val hashPattern = Regex("[0-9a-f]{64}")
internal val idPattern = Regex("[0-9a-f]{32}")
internal fun now() = System.currentTimeMillis()
internal fun obj(vararg pairs: Pair<String, Any?>) = JSONObject().also { j -> pairs.forEach { j.put(it.first, it.second) } }
internal fun JSONObject.copy() = JSONObject(toString())
internal fun JSONObject.sub(key: String) = optJSONObject(key) ?: JSONObject().also { put(key, it) }
internal fun JSONObject.field(k: String, def: String) = optJSONObject(k)?.optString("value", def) ?: def
internal fun JSONObject.flag(k: String, def: Boolean) = optJSONObject(k)?.optBoolean("value", def) ?: def
internal fun JSONObject.num(k: String, def: Int) = optJSONObject(k)?.optInt("value", def) ?: def
internal fun JSONObject.canSend() = !flag("paused", false) && field("direction","both") != "receive"
internal fun JSONObject.canReceive() = !flag("paused", false) && field("direction","both") != "send"
internal fun JSONArray.items() = (0 until length()).mapNotNull { optJSONObject(it) }
internal fun JSONObject.key() = optString(ORIGIN) + ":" + optLong(SEQ)
internal fun JSONObject.identity() = obj(ORIGIN to getString(ORIGIN), SEQ to getLong(SEQ))
internal fun JSONObject.newer(other: JSONObject) = compareValuesBy(this, other,
    { it.optLong(AT) }, { it.optLong(SEQ) }, { it.optString(ORIGIN) }) > 0
internal fun ByteArray.hex(): String {
    val digits = "0123456789abcdef"
    return buildString(size*2) { for (b in this@hex) { append(digits[(b.toInt() and 255) shr 4]);append(digits[b.toInt() and 15]) } }
}
internal fun sha(data: ByteArray) = MessageDigest.getInstance("SHA-256").digest(data).hex()
internal fun sha(s: String) = sha(s.toByteArray())
internal fun load(file: File): JSONObject {
    val store = AtomicFile(file)
    return if (file.exists() || File(file.path+".bak").exists()) JSONObject(store.readFully().decodeToString()) else obj()
}
internal fun save(file: File, json: JSONObject) {
    val store = AtomicFile(file)
    val s = store.startWrite()
    try { s.write(json.toString().toByteArray());store.finishWrite(s) }
    catch (e: Exception) { store.failWrite(s);throw e }
}
internal fun newId() = UUID.randomUUID().toString().replace("-", "")
internal fun JSONObject.summary() = sha(keys().asSequence().filter { optLong(it)>0 }.sorted()
    .joinToString("") { "$it:${getLong(it)}\n" }).take(16)
internal fun JSONObject.rehash() {
    val lines = mutableListOf<String>()
    fun add(prefix: String, source: JSONObject) {
        for (k in source.keys()) {
            val field = source.getJSONObject(k)
            lines += "$prefix/$k:${field.getLong("at")}:${field.getString("by")}\n"
        }
    }
    add("g", sub("global"))
    val devices = sub("devices")
    for (id in devices.keys()) add(id, devices.getJSONObject(id))
    put("version", sha(lines.sorted().joinToString("")))
}
internal fun validSetting(k: String, v: Any): Boolean {
    fun number(hi: Int) = v is Number && v.toDouble()==v.toInt().toDouble() && v.toInt() in 1..hi
    if(k.isBlank() || k.length>96 || k.any{ it in "\r\n:/" }) return false
    return when(k) {
        "images","startup","buttons","paused","tray_notify" -> v is Boolean
        "name" -> v is String && v.isNotBlank() && v.toByteArray().size<=160
        "direction" -> v in listOf("both","receive","send")
        "tile" -> v=="open" || v=="send"
        "web_minutes" -> number(1440)
        "history_limit" -> number(1000)
        "cache_limit" -> number(512*1024*1024)
        "text_limit" -> number(MAX_TEXT)
        "image_limit" -> number(MAX_IMAGE)
        else -> true
    }
}
internal class Ledger(val dir: File, val id: String, name: String, val warn: (String)->Unit) {
    private val stateFile = File(dir,"state.json")
    private val history = File(dir,"history.jsonl")
    val images = File(dir,"images").apply { mkdirs() }
    val state = load(stateFile)
    val settings = state.sub("settings")
    val devices = settings.sub("devices")
    val global = settings.sub("global")
    val own get() = devices.getJSONObject(id)
    val versions = state.sub("versions")
    val through = state.sub("through")
    private val extra = state.sub("extra")
    private val index = state.optJSONArray("index")?.items()?.toMutableList() ?: mutableListOf()
    private val tombs = state.optJSONArray("tombstones")?.items()?.toMutableList() ?: mutableListOf()
    var latest = state.sub("latest")
        private set
    val manual = state.optJSONArray("manual") ?: JSONArray().also { state.put("manual",it) }
    private var next = maxOf(state.optLong("reserved"),versions.optLong(id))
    var dirty = false
    init {
        if (!devices.has(id)) {
            merge(obj("devices" to obj(id to obj("name" to name, "platform" to "android","startup" to false))),true)
            flush()
        }
    }
    fun flush(close: Boolean=false) {
        if (!dirty && !close) return
        if(close)state.put("reserved",next)
        state.put("index",JSONArray(index)).put("tombstones",JSONArray(tombs)).put("latest",latest)
        save(stateFile,state)
        dirty=false
    }
    fun merge(doc: JSONObject, local: Boolean=false): Boolean {
        var changed = false
        val actions = mutableListOf<()->Unit>()
        fun fields(dest: JSONObject, src: JSONObject?) {
            if(src==null)return
            for(k in src.keys()) {
                val old=dest.optJSONObject(k)?:obj()
                val f=if(local)obj("value" to src.get(k),"at" to maxOf(now(),old.optLong("at")+1),"by" to id)
                    else src.optJSONObject(k) ?: continue
                if(!validSetting(k,f.opt("value")?:JSONObject.NULL) || !idPattern.matches(f.optString("by"))) {
                    require(!local){"设置值无效 $k"};continue
                }
                if (f.optLong("at")>old.optLong("at") || f.optLong("at")==old.optLong("at") && f.optString("by")>old.optString("by"))
                    actions += { dest.put(k,f);changed=true }
            }
        }
        fields(global,doc.optJSONObject("global"))
        val ds=doc.optJSONObject("devices")
        if(ds!=null)for(device in ds.keys()) {
            if(!idPattern.matches(device)){ require(!local){"设备 ID 无效"};continue }
            val dst=devices.optJSONObject(device)?:obj()
            fields(dst,ds.optJSONObject(device))
            actions += { if(dst.length()>0)devices.put(device,dst) }
        }
        actions.forEach { it() }
        if(changed){ settings.rehash();dirty=true }
        return changed
    }
    fun image(hash:String): File {
        require(hashPattern.matches(hash)){"无效的图片摘要"}
        return File(images,"$hash.png")
    }
    fun stage(src: InputStream,limit: Int=global.num("image_limit", MAX_IMAGE)): Pair<File,JSONObject> {
        val tmp=File.createTempFile("incoming-", ".tmp",dir)
        try {
            val hash=MessageDigest.getInstance("SHA-256")
            val buf=ByteArray(32768)
            var size=0
            tmp.outputStream().use { out ->
                while(true){
                    val n=src.read(buf);if(n<0)break
                    size+=n;require(size<=limit){"图片超过限制 $limit 字节"}
                    out.write(buf,0,n);hash.update(buf,0,n)
                }
            }
            val cfg=BitmapFactory.Options().apply { inJustDecodeBounds=true }
            BitmapFactory.decodeFile(tmp.path,cfg)
            require(cfg.outMimeType=="image/png"&&cfg.outWidth>0&&cfg.outHeight>0&&cfg.outWidth.toLong()*cfg.outHeight<=32L*1024*1024){"PNG 无效或像素过多"}
            val h=hash.digest().hex()
            return tmp to obj("type" to "image","mime_type" to "image/png","hash" to h,IMAGE to h,"size" to size)
        }catch(e:Exception){tmp.delete();throw e}
    }
    fun seal(origin:String,seq:Long) {
        if(seq<=through.optLong(origin))return
        var v=seq
        val pending=extra.optJSONObject(origin)
        if(pending!=null){
            pending.keys().asSequence().toList().filter{it.toLong()<=seq}.forEach{pending.remove(it)}
            while(pending.remove((v+1).toString())!=null)v++
            if(pending.length()==0)extra.remove(origin)
        }
        through.put(origin,v);versions.put(origin,maxOf(v,versions.optLong(origin)));dirty=true
    }
    fun seen(r:JSONObject):Boolean {
        val origin=r.optString(ORIGIN);val seq=r.optLong(SEQ)
        return seq<=through.optLong(origin)||extra.optJSONObject(origin)?.has(seq.toString())==true
    }
    private fun mark(r:JSONObject) {
        val origin=r.getString(ORIGIN);val seq=r.getLong(SEQ)
        if(origin==id || seq==through.optLong(origin)+1)seal(origin,seq)
        else{
            versions.put(origin,maxOf(seq,versions.optLong(origin)))
            extra.sub(origin).put(seq.toString(),seq);dirty=true
        }
    }
    fun deleted(r:JSONObject) = tombs.any { t ->
        t.optJSONObject("target")?.key()==r.key() || t.optLong("clear_before")>=r.getLong(AT)
    }
    fun allowed(r:JSONObject) = when(r.getString("type")){
        "text" -> r.optInt("size")<=global.num("text_limit", MAX_TEXT)
        "image" -> global.flag("images",true) && r.optInt("size")<=minOf(global.num("image_limit",MAX_IMAGE),global.num("cache_limit",32*1024*1024))
        else -> true
    }
    fun validate(r:JSONObject) {
        require(idPattern.matches(r.optString(ORIGIN)) && r.optLong(SEQ)>0 && r.optLong(AT)>0){"来源无效"}
        val size=r.optInt("size")
        when(r.getString("type")){
            "text" -> {
                val s=r.getString("text")
                require(!r.has(IMAGE) && size in 1..MAX_TEXT && s.toByteArray().size==size && !s.contains('\u0000') && sha(s)==r.getString("hash") && r.optString("mime_type")=="text/plain"){"文本长度或哈希错误"}
            }
            "image" -> require(!r.has("text") && size in 1..MAX_IMAGE && r.optString("mime_type")=="image/png" && hashPattern.matches(r.optString(IMAGE)) && r.optString(IMAGE)==r.optString("hash")){"图片元数据错误"}
            "tombstone" -> {
                require(!r.has("text")&&!r.has(IMAGE)&&size==0)
                val target=r.optJSONObject("target")
                require(if(target==null)r.optLong("clear_before")>0 else idPattern.matches(target.optString(ORIGIN))&&target.optLong(SEQ)>0){"删除标记错误"}
            }
            else -> error("不支持的类型")
        }
    }
    // Call under the node lock. Long-lived index entries contain no text or PNG data.
    fun accept(r:JSONObject,tmp:File?,local:Boolean,force:Boolean=false):Boolean {
        val tomb=r.optString("type")=="tombstone"
        require(if(local)own.canSend() else own.canReceive()){"同步已暂停或方向不允许"}
        if(!local){
            validate(r)
            if(r.optString(ORIGIN)==id||seen(r))return false
        }
        val duplicate=!tomb&&!force&&!r.optBoolean("resend")&&latest.optString("hash")==r.optString("hash")&&!deleted(latest)
        if(!allowed(r)){
            require(!local){"内容超限或图片同步已关闭"}
            mark(r);return false
        }
        if(local){
            if(duplicate)return false
            if(force&&!tomb)r.put("resend",true)
            if(next>=state.optLong("reserved")){state.put("reserved",next+256);dirty=true;flush()}
            val stamp=maxOf(now(),latest.optLong(AT)+1,(tombs.maxOfOrNull{it.optLong("clear_before")}?:0L)+1)
            r.put(ORIGIN,id).put(SEQ,++next).put(AT,stamp)
            if(tomb&&!r.has("target"))r.put("clear_before",stamp)
            validate(r)
        }
        if(tomb){
            if(r.has("clear_before"))tombs.removeAll{it.has("clear_before")&&it.optLong("clear_before")<=r.getLong("clear_before")}
            tombs.add(r)
            trim()
        }else if(!deleted(r)){
            if(!duplicate){
                if(r.has(IMAGE)){
                    val dest=image(r.getString(IMAGE))
                    require(dest.isFile || tmp?.renameTo(dest)==true){"图片未缓存"}
                }
                RandomAccessFile(history,"rw").use { f ->
                    val len=f.length()
                    if(len==0L)f.writeBytes("{\"format\":1}\n")
                    else {f.seek(len-1);if(f.read()!=10)f.write(10)}
                    f.write((r.toString()+"\n").toByteArray())
                }
                val ref=r.identity().put(AT,r.getLong(AT))
                if(r.has(IMAGE))ref.put(IMAGE,r.getString(IMAGE)).put("size",r.getInt("size"))
                index.add(ref);index.sortBy{it.getLong(AT)}
                trim()
            }
            if(r.newer(latest))latest=r.copy().also{it.remove("text")}
        }
        mark(r)
        if(tomb)flush()
        if(tomb||state.optInt("dead")>=maxOf(index.size,32))compact()
        return true
    }
    private fun trim(){
        val counts=index.filter{it.has(IMAGE)}.groupingBy{it.getString(IMAGE)}.eachCount().toMutableMap()
        var bytes=counts.keys.sumOf{image(it).length()}
        fun drop(ref:JSONObject) {
            state.put("dead",state.optInt("dead")+1)
            if(!ref.has(IMAGE))return
            val h=ref.getString(IMAGE)
            val left=counts.getValue(h)-1;counts[h]=left
            if(left==0){
                val file=image(h);bytes-=file.length();file.delete()
                File(dir,"thumb-$h.jpg").delete()
            }
        }
        if(tombs.isNotEmpty())index.removeAll{ref->if(deleted(ref)){drop(ref);true}else false}
        while(index.size>global.num("history_limit",50)||bytes>global.num("cache_limit",32*1024*1024))drop(index.removeAt(0))
    }
    private fun scan(visit:(JSONObject)->Unit) {
        if(!history.isFile)return
        val live=index.map{it.key()}.toMutableSet()
        var lineNo=0
        history.forEachLine { line ->
            lineNo++
            if(lineNo!=1 || line!="{\"format\":1}"){
                val r=runCatching{JSONObject(line).also{validate(it)}}.getOrNull()
                if(r==null)warn("历史第 $lineNo 行损坏，已跳过")
                else if(live.remove(r.key()))visit(r)
            }
        }
    }
    private fun compact(){
        val tmp=File(dir,"history.tmp")
        tmp.bufferedWriter().use{out->
            out.write("{\"format\":1}\n");scan{out.write(it.toString());out.newLine()}
        }
        if(tmp.renameTo(history))state.put("dead",0)
    }
    fun find(k:JSONObject): JSONObject {
        var found:JSONObject?=null
        scan{if(it.key()==k.key())found=it}
        return found?:error("记录已删除或过期")
    }
    fun history(page:Int):JSONObject{
        val refs=index.asReversed().drop(page.coerceIn(0,10000)*20).take(20)
        val items=refs.associate{it.key() to obj()}.toMutableMap()
        scan{r->if(items.containsKey(r.key())){
            if(r.has("text")){val s=r.getString("text");val end=s.offsetByCodePoints(0,minOf(120,s.codePointCount(0,s.length)));r.put("text",if(end<s.length)s.substring(0,end)+"…" else s)}
            items[r.key()]=r
        }}
        return obj("items" to JSONArray(items.values.filter{it.length()>0}),"total" to index.size)
    }
    fun batch(request:JSONObject):JSONObject {
        val out=obj("versions" to versions.copy(),"through" to through.copy())
        if(request.optString("settings_version")!=settings.optString("version"))out.put("settings",settings.copy())
        if(request.optBoolean("skip")||!own.canSend())return out.put("skip",true)
        val cursor=request.optJSONObject("versions")?:obj()
        val refs=(tombs+index).filter{it.optLong(SEQ)>cursor.optLong(it.optString(ORIGIN))}
            .sortedWith(compareBy({it.optString(ORIGIN)},{it.optLong(SEQ)}))
        val page=refs.take(50)
        val items=page.associateBy{it.key()}.toMutableMap()
        if(page.any{!it.has("type")})scan{r->if(items.containsKey(r.key()))items[r.key()]=r}
        var bytes=0
        val result=JSONArray()
        for(r in items.values){
            if(!r.has("type"))continue
            bytes+=r.toString().toByteArray().size+if(r.has(IMAGE))r.optInt("size") else 0
            if(bytes>MAX_BATCH-1024*1024)break
            result.put(r)
        }
        return out.put("records",result).put("more",refs.size>page.size||bytes>MAX_BATCH-1024*1024)
    }
}
