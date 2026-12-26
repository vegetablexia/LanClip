package dev.lanclip

import android.app.*
import android.content.*
import android.content.pm.PackageManager
import android.database.Cursor
import android.database.MatrixCursor
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.drawable.Icon
import android.net.*
import android.os.*
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.service.quicksettings.TileService
import android.widget.Toast
import org.json.JSONObject
import java.io.*
import java.util.concurrent.Executors

internal const val OPEN="dev.lanclip.OPEN"
internal const val TILE="dev.lanclip.TILE"
internal const val SEND="dev.lanclip.SEND"
internal const val COPY="dev.lanclip.COPY"
internal const val PAUSE="dev.lanclip.PAUSE"
internal const val RUNNING="status"
internal const val ARRIVED="received"
internal val ui=Handler(Looper.getMainLooper())
internal val io=Executors.newFixedThreadPool(2)
internal fun Context.toast(msg:String){ui.post{Toast.makeText(this,msg,Toast.LENGTH_LONG).show()}}
internal val Context.lan get()=(applicationContext as LanApp).node
internal fun Context.startNode() {
    runCatching{startForegroundService(Intent(this,NodeService::class.java))}
        .onFailure{lan.warn("前台服务启动失败 ${it.message}");toast("服务启动被限制，请打开应用并检查自启动和电池设置")}
}
internal fun Context.activityIntent(action:String):PendingIntent = PendingIntent.getActivity(this,action.hashCode(),
    Intent(this,MainActivity::class.java).setAction(action).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP),
    PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
internal fun Context.canNotify() = (Build.VERSION.SDK_INT<33||checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS)==PackageManager.PERMISSION_GRANTED)
    && getSystemService(NotificationManager::class.java).areNotificationsEnabled()

class LanApp:Application(){
    internal val node by lazy { Node(this) }
    @Volatile internal var active=false
    internal var statusListener:(()->Unit)?=null
    internal var serviceListener:(()->Unit)?=null
    override fun onCreate(){
        super.onCreate()
        getSystemService(NotificationManager::class.java).apply{
            createNotificationChannel(NotificationChannel(RUNNING,"节点运行状态",NotificationManager.IMPORTANCE_LOW))
            createNotificationChannel(NotificationChannel(ARRIVED,"接收内容与剪切板提醒",NotificationManager.IMPORTANCE_DEFAULT))
        }
        node.onChange={ui.post{statusListener?.invoke();serviceListener?.invoke()}}
        node.write={r->ui.post{receive(r)}}
    }
    internal fun copyRecord(r:JSONObject){
        val clip=if(r.has(IMAGE))ClipData.newUri(contentResolver,"LanClip",pngUri(node.port,r.getString(IMAGE)))
            else ClipData.newPlainText("LanClip",r.getString("text"))
        getSystemService(ClipboardManager::class.java).setPrimaryClip(clip)
    }
    private fun receive(r:JSONObject){
        if(node.group?.status()?.optJSONObject("current")?.key()!=r.key())return
        val copied=runCatching{copyRecord(r)}.isSuccess
        if(copied&&active)return
        if(!canNotify()){if(!copied)node.warn("无法后台写入剪切板，通知未授权，请在历史中复制");return}
        val group=node.group?:return
        val origin=group.settings().sub("devices").optJSONObject(r.getString(ORIGIN))?.field("name","组内设备")?:"组内设备"
        val intent=Intent(this,MainActivity::class.java).setAction(COPY).putExtra("key",r.identity().toString())
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        val pi=PendingIntent.getActivity(this,341,intent,PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        val notification=Notification.Builder(this,ARRIVED).setSmallIcon(R.drawable.ic_clip)
            .setContentTitle("$origin · 点击复制到剪切板").setAutoCancel(true).setContentIntent(pi)
            .setContentText(if(r.has(IMAGE))"收到 PNG 图片" else r.optString("text").take(100))
        io.execute{
            if(r.has(IMAGE))runCatching{notification.setLargeIcon(thumbnail(group.db,r.getString(IMAGE)))}
            runCatching{getSystemService(NotificationManager::class.java).notify(2,notification.build())}
                .onFailure{node.warn("接收通知不可用 ${it.message}")}
        }
    }
}
class NodeService:Service(){
    private var last=""
    private val monitor by lazy {getSystemService(ConnectivityManager::class.java)}
    private val callback=object:ConnectivityManager.NetworkCallback(){
        override fun onAvailable(network:Network){lan.group?.refresh()}
        override fun onLinkPropertiesChanged(network:Network,linkProperties:LinkProperties){lan.group?.refresh()}
    }
    private val screen=object:BroadcastReceiver(){
        override fun onReceive(context:Context,intent:Intent){
            lan.screen=intent.action==Intent.ACTION_SCREEN_ON
            if(lan.screen)lan.group?.refresh()
        }
    }
    override fun onCreate(){
        super.onCreate()
        startForeground(1,notification("正在启动节点",false,true))
        (application as LanApp).serviceListener={update()}
        lan.screen=getSystemService(PowerManager::class.java).isInteractive
        runCatching{monitor.registerDefaultNetworkCallback(callback)}.onFailure{lan.warn("网络回调不可用")}
        val filter=IntentFilter(Intent.ACTION_SCREEN_ON).apply{addAction(Intent.ACTION_SCREEN_OFF)}
        if(Build.VERSION.SDK_INT>=33)registerReceiver(screen,filter,RECEIVER_NOT_EXPORTED) else registerReceiver(screen,filter)
    }
    override fun onStartCommand(intent:Intent?,flags:Int,startId:Int):Int{
        io.execute{
            lan.start()
            val g=lan.group
            if(intent?.action==PAUSE&&g!=null)runCatching{g.local("paused",!g.status().getBoolean("paused"))}
            ui.post{update()}
        }
        return START_STICKY
    }
    private fun notification(text:String,paused:Boolean,buttons:Boolean):Notification{
        val b=Notification.Builder(this,RUNNING).setSmallIcon(R.drawable.ic_clip).setOngoing(true)
            .setContentTitle("LanClip").setContentText(text).setContentIntent(activityIntent(OPEN)).setOnlyAlertOnce(true)
        if(buttons){
            val pause=PendingIntent.getService(this,4,Intent(this,NodeService::class.java).setAction(PAUSE),PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            val icon=Icon.createWithResource(this,R.drawable.ic_clip)
            b.addAction(Notification.Action.Builder(icon,if(paused)"恢复" else "暂停",pause).build())
            b.addAction(Notification.Action.Builder(icon,"发送剪切板",activityIntent(SEND)).build())
        }
        return b.build()
    }
    private fun update(){
        val s=lan.group?.status()
        val paused=s?.optBoolean("paused")==true
        val text=if(s==null)lan.errorText.ifBlank{"请先完成配置"} else
            "${if(paused)"已暂停" else "同步中"} · ${s.getInt("online")} 台在线 · 端口 ${s.getInt("port")}"
        val buttons=s?.optBoolean("buttons",true)==true
        if(last==text+buttons)return
        last=text+buttons
        runCatching{getSystemService(NotificationManager::class.java).notify(1,notification(text,paused,buttons))}
    }
    override fun onDestroy(){
        (application as LanApp).serviceListener=null
        runCatching{monitor.unregisterNetworkCallback(callback)}
        runCatching{unregisterReceiver(screen)}
        io.execute{lan.stop()}
        super.onDestroy()
    }
    override fun onBind(intent:Intent?)=null
}
class BootReceiver:BroadcastReceiver(){
    override fun onReceive(context:Context,intent:Intent){
        if(intent.action!=Intent.ACTION_BOOT_COMPLETED)return
        val pending=goAsync()
        io.execute{
            try{
                val node=context.lan
                if(node.port!=0){
                    val state=load(File(context.filesDir,"groups/${node.port}/state.json"))
                    if(state.sub("settings").sub("devices").sub(node.id).flag("startup",false))context.startNode()
                }
            }finally{pending.finish()}
        }
    }
}
class SendTile:TileService(){
    override fun onTileAdded(){getSharedPreferences("guide",0).edit().putBoolean("tile",true).apply()}
    override fun onTileRemoved(){getSharedPreferences("guide",0).edit().putBoolean("tile",false).apply()}
    @Suppress("DEPRECATION")
    override fun onClick(){
        super.onClick()
        val action=TILE
        if(Build.VERSION.SDK_INT>=34)startActivityAndCollapse(activityIntent(action))
        else startActivityAndCollapse(Intent(this,MainActivity::class.java).setAction(action).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP))
    }
}
internal fun pngUri(port:Int,hash:String)=Uri.parse("content://dev.lanclip.png/$port/$hash.png")
class PngProvider:ContentProvider(){
    override fun onCreate()=true
    private fun file(uri:Uri):File{
        val parts=uri.pathSegments
        require(parts.size==2&&parts[0].toInt() in 10000..49151&&hashPattern.matches(parts[1].removeSuffix(".png")))
        return File(requireNotNull(context).filesDir,"groups/${parts[0]}/images/${parts[1].removeSuffix(".png")}.png")
    }
    override fun getType(uri:Uri)="image/png"
    override fun openFile(uri:Uri,mode:String):ParcelFileDescriptor{
        require(mode=="r")
        return ParcelFileDescriptor.open(file(uri),ParcelFileDescriptor.MODE_READ_ONLY)
    }
    override fun query(uri:Uri,projection:Array<out String>?,selection:String?,selectionArgs:Array<out String>?,sortOrder:String?):Cursor{
        val f=file(uri)
        val fields=projection?.toList()?:listOf(OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE)
        return MatrixCursor(fields.toTypedArray()).also{c->c.addRow(fields.map{when(it){OpenableColumns.DISPLAY_NAME->"LanClip.png";OpenableColumns.SIZE->f.length();else->null}})}
    }
    override fun insert(uri:Uri,values:ContentValues?):Uri?=null
    override fun delete(uri:Uri,selection:String?,selectionArgs:Array<out String>?)=0
    override fun update(uri:Uri,values:ContentValues?,selection:String?,selectionArgs:Array<out String>?)=0
}
internal fun thumbnail(db:Ledger,hash:String):Bitmap{
    val input=db.image(hash);val thumb=File(db.dir,"thumb-$hash.jpg")
    if(thumb.exists())BitmapFactory.decodeFile(thumb.path)?.let{return it}
    val cfg=BitmapFactory.Options().apply{inJustDecodeBounds=true}
    BitmapFactory.decodeFile(input.path,cfg);cfg.inJustDecodeBounds=false;cfg.inSampleSize=1
    while(maxOf(cfg.outWidth,cfg.outHeight)/cfg.inSampleSize>240)cfg.inSampleSize*=2
    val bmp=BitmapFactory.decodeFile(input.path,cfg)?:error("图片已过期")
    thumb.outputStream().use{bmp.compress(Bitmap.CompressFormat.JPEG,85,it)}
    return bmp
}
internal fun Context.album(group:Group,hash:String){
    val file=group.db.image(hash)
    val meta=ContentValues().apply{
        put(MediaStore.Images.Media.DISPLAY_NAME,"LanClip-${now()}.png")
        put(MediaStore.Images.Media.MIME_TYPE,"image/png")
        put(MediaStore.Images.Media.RELATIVE_PATH,"Pictures/LanClip")
        put(MediaStore.Images.Media.IS_PENDING,1)
    }
    val uri=contentResolver.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI,meta)?:error("无法创建相册文件")
    try{
        checkNotNull(contentResolver.openOutputStream(uri)).use{dest->file.inputStream().use{it.copyTo(dest)}}
        meta.clear();meta.put(MediaStore.Images.Media.IS_PENDING,0)
        contentResolver.update(uri,meta,null,null)
    }catch(e:Exception){contentResolver.delete(uri,null,null);throw e}
}
internal fun Context.sendUri(g:Group,uri:Uri):Delivery {
    fun input()=contentResolver.openInputStream(uri)?:error("无法读取图片")
    val cfg=BitmapFactory.Options().apply{inJustDecodeBounds=true}
    input().use{BitmapFactory.decodeStream(it,null,cfg)}
    require(cfg.outWidth>0&&cfg.outHeight>0&&cfg.outWidth.toLong()*cfg.outHeight<=32L*1024*1024){"图片无效或像素过多"}
    if(cfg.outMimeType=="image/png")return input().use{g.image(it)}
    val bmp=input().use{BitmapFactory.decodeStream(it)}?:error("无法解码图片")
    val tmp=File.createTempFile("converted-", ".png",cacheDir)
    try{
        tmp.outputStream().use{check(bmp.compress(Bitmap.CompressFormat.PNG,100,it))}
        return tmp.inputStream().use{g.image(it)}
    }finally{bmp.recycle();tmp.delete()}
}
