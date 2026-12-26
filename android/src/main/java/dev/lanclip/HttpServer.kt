package dev.lanclip

import android.util.Base64
import org.json.JSONObject
import java.io.*
import java.net.ServerSocket
import java.net.Socket
import java.util.concurrent.*
import kotlin.concurrent.thread

private class Limited(val stream:InputStream,var left:Int):InputStream(){
    override fun read():Int {
        if(left==0)return -1
        val b=stream.read();if(b<0)throw EOFException()
        left--;return b
    }
    override fun read(buf:ByteArray,offset:Int,len:Int):Int{
        if(left==0)return -1
        val n=stream.read(buf,offset,minOf(left,len));if(n<0)throw EOFException()
        left-=n;return n
    }
}
private class Response(val status:Int=200,val mime:String="application/json; charset=utf-8",val bytes:ByteArray=ByteArray(0),val file:File?=null)
private fun json(v:Any=obj("ok" to true),code:Int=200)=Response(code,bytes=v.toString().toByteArray())
private fun missing()=json(obj("error" to "未启用或不存在"),404)
private fun png(file:File)=if(file.isFile)Response(mime="image/png",file=file) else missing()

internal class HttpServer(private val g:Group,private val listener:ServerSocket) {
    private val pool=ThreadPoolExecutor(0,12,45L,TimeUnit.SECONDS,SynchronousQueue())
    private val node=g.node
    private val sockets=ConcurrentHashMap.newKeySet<Socket>()
    fun start(){
        thread(name="lanclip-http",isDaemon=true){
            while(!g.closed){
                val socket=try{listener.accept()}catch(_:IOException){return@thread}
                sockets.add(socket)
                try{
                    pool.execute{
                        try{socket.use{serve(it)}}catch(_:IOException){}catch(e:Exception){node.warn("HTTP ${e.message}")}
                        finally{sockets.remove(socket)}
                    }
                }catch(_:RejectedExecutionException){sockets.remove(socket);socket.close()}
            }
        }
    }
    fun close(){
        listener.close()
        pool.shutdown()
        // Current /api/port must finish its response. Idle connections close on timeout.
        for(s in sockets)if(s.isClosed)sockets.remove(s)
    }
    private fun line(input:InputStream):String {
        val buf=StringBuilder()
        while(buf.length<8192){
            val c=input.read();if(c<0)throw EOFException()
            if(c==10)return buf.toString()
            if(c!=13)buf.append(c.toChar())
        }
        throw IOException("header too large")
    }
    private fun serve(s:Socket){
        s.soTimeout=45000;s.tcpNoDelay=true
        val input=s.getInputStream().buffered()
        val output=s.getOutputStream().buffered()
        while(!g.closed){
            val parts=line(input).split(" ")
            if(parts.size!=3)return
            val(method,url,version)=parts
            val headers=mutableMapOf<String,String>()
            var headerBytes=0
            while(true){
                val h=line(input);if(h.isEmpty())break
                headerBytes+=h.length;if(headerBytes>16384)return
                headers[h.substringBefore(':').lowercase()]=h.substringAfter(':').trim()
            }
            val size=headers["content-length"]?.toIntOrNull()?:0
            val body=Limited(input,size.coerceAtLeast(0))
            val response=try{
                if(size<0 || headers.containsKey("transfer-encoding") || size>MAX_BATCH)json(obj("error" to "需要有效的 Content-Length，单批上限 24 MB"),413)
                else route(method,url,headers,body,s.inetAddress.hostAddress?:"")
            }catch(e:Exception){json(obj("error" to (e.message?:"请求失败")),400)}
            val keep=!g.closed&&version=="HTTP/1.1"&&headers["connection"]?.lowercase()!="close"&&body.left==0
            val length=response.file?.length()?:response.bytes.size.toLong()
            val msg=if(response.status==200)"OK" else "Error"
            val head="HTTP/1.1 ${response.status} $msg\r\nContent-Type: ${response.mime}\r\nContent-Length: $length\r\nCache-Control: no-store\r\nConnection: ${if(keep)"keep-alive" else "close"}\r\n\r\n"
            output.write(head.toByteArray())
            if(method!="HEAD"){
                if(response.file!=null)response.file.inputStream().use{it.copyTo(output,32768)}
                else output.write(response.bytes)
            }
            output.flush()
            if(!keep)return
        }
    }
    private fun route(method:String,url:String,h:Map<String,String>,body:Limited,host:String):Response {
        if(g.closed)return missing()
        val path=url.substringBefore('?')
        val type=h["content-type"]?.substringBefore(';')
        fun read(max:Int=1024*1024):JSONObject{
            require(body.left<=max){"请求超过大小限制"}
            if(body.left==0)return obj()
            require(type=="application/json"){"需要 application/json"}
            return JSONObject(body.readBytes().decodeToString())
        }
        fun ack(value:JSONObject=obj())=json(value.put("app",APP).put("from",g.id).put("platform","android"))
        if(path.startsWith("/peer/")){
            require(h["x-lanclip-app"]==null||h["x-lanclip-app"]==APP)
            if((method=="GET"||method=="HEAD")&&path.startsWith("/peer/image/")){
                require(h["x-lanclip-app"]==APP)
                if(method=="GET"&&!g.sending())return json(obj("error" to "同步已暂停"),409)
                return png(g.db.image(path.substringAfterLast('/')))
            }
            if(method!="POST")return missing()
            if(path in listOf("/peer/push","/peer/push-image")&&!g.receiving())return json(obj("error" to "同步已暂停"),409)
            if(path=="/peer/push-image"){
                val from=h["x-lanclip-from"]?:""
                require(idPattern.matches(from)&&from!=g.id&&h["x-lanclip-app"]==APP&&type=="image/png")
                val record=JSONObject(Base64.decode(h.getValue("x-lanclip-record"),Base64.NO_WRAP or Base64.URL_SAFE or Base64.NO_PADDING).decodeToString())
                g.db.validate(record)
                require(record.optString("type")=="image"&&record.getInt("size")==body.left)
                if(!synchronized(g){g.db.allowed(record)})return json(obj("error" to "图片超限或已禁用"),413)
                g.image(body,record,from);g.observe(host,from);return ack()
            }
            val data=read(if(path=="/peer/push")MAX_BATCH else 1024*1024)
            val from=data.getString("from")
            require(data.optString("app")==APP&&idPattern.matches(from)&&from!=g.id){"应用标识或设备 ID 不匹配"}
            when(path){
                "/peer/push"->{
                    val records=data.getJSONArray("records")
                    require(records.length()<=50)
                    for(r in records.items())g.accept(r,from=from)
                    g.observe(host,from,data.optString("platform"))
                }
                "/peer/settings","/peer/sync"->{
                    data.optJSONObject("settings")?.let{g.patch(it,from)}
                    g.observe(host,from,data.optString("platform"),data.optBoolean("manual"),data.optBoolean("offer"))
                    if(path=="/peer/sync")return ack(g.batch(data))
                }
                else->return missing()
            }
            return ack()
        }
        if(!g.web())return missing()
        if(h["x-lanclip-poll"]!="1")g.enable()
        if(method=="GET"){
            return when(path){
                "/","/style.css","/app.js"->{
                    val file=if(path=="/")"index.html" else path.drop(1)
                    val mime=when(file){"index.html"->"text/html";"style.css"->"text/css";else->"text/javascript"}
                    Response(mime="$mime; charset=utf-8",bytes=node.context.assets.open(file).use{it.readBytes()})
                }
                "/api/status"->json(g.status())
                "/api/peers"->json(g.peerList())
                "/api/settings"->json(g.settings())
                "/api/random"->json(obj("port" to node.randomPort()))
                "/api/history"->json(g.history(url.substringAfter("page=","0").substringBefore('&').toIntOrNull()?:0))
                "/api/logs"->json(obj("text" to node.logs()))
                else->if(path.startsWith("/api/history/image/"))png(g.db.image(path.substringAfterLast('/')))else missing()
            }
        }
        if(method!="POST")return missing()
        fun sent(d:Delivery)=json(obj("ok" to true,"sent" to d.channels,"duplicate" to d.duplicate))
        when(path){
            "/api/send"->{val data=read(2*1024*1024);require(data.optString("type")=="text");return sent(g.text(data.getString("text")))}
            "/api/send-image"->{require(type=="image/png"&&body.left<=g.limit()){"仅支持限额内 PNG"};return sent(g.image(body))}
            "/api/resend"->return sent(g.resend(read()))
            "/api/history/delete"->g.remove(read())
            "/api/clear"->g.remove()
            "/api/settings"->g.patch(read())
            "/api/peers"->g.add(read().getString("host"))
            "/api/pause","/api/resume"->g.local("paused",path.endsWith("pause"))
            "/api/webui/close"->g.enable(false)
            "/api/port"->{node.configure(read().getInt("port"));return json(obj("port" to node.port))}
            else->return missing()
        }
        return json()
    }
}
