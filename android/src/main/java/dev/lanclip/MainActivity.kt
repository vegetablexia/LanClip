package dev.lanclip

import android.Manifest
import android.app.*
import android.content.*
import android.content.pm.PackageManager
import android.content.res.ColorStateList
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.Icon
import android.net.Uri
import android.os.*
import android.provider.Settings
import android.text.InputType
import android.view.*
import android.widget.*
import org.json.JSONObject
import java.net.NetworkInterface
import java.text.DateFormat
import java.util.Date

class MainActivity:Activity(){
    private val app get()=application as LanApp
    private val green=Color.rgb(13,101,85)
    private val ink=Color.rgb(24,52,52)
    private val muted=Color.rgb(80,105,102)
    private val white=Color.WHITE
    private lateinit var root:LinearLayout
    private lateinit var scroll:ScrollView
    private var summary:TextView?=null
    private var suggestion:Button?=null
    private var pauseButton:Button?=null
    @Volatile private var screen="剪切板"
    private var page=0
    private var currentPort=-1
    private var ready=false
    private var configuring=false
    private var pending:Intent?=null
    @Volatile private var generation=0
    private fun dp(n:Int)=(n*resources.displayMetrics.density+0.5).toInt()
    private fun rect(fill:Int,radius:Int=14)=GradientDrawable().apply{setColor(fill);cornerRadius=dp(radius).toFloat()}
    private fun LinearLayout.attach(view:View,weight:Float=0f){
        val horizontal=orientation==LinearLayout.HORIZONTAL
        val params=LinearLayout.LayoutParams(if(horizontal)if(weight>0)0 else -2 else -1,-2,weight)
        params.setMargins(0,dp(3),if(horizontal)dp(5)else 0,dp(3))
        addView(view,params)
    }
    private fun LinearLayout.label(s:String,size:Int=15,color:Int=ink,bold:Boolean=false)=TextView(this@MainActivity).also{
        it.text=s;it.textSize=size.toFloat();it.setTextColor(color);it.setLineSpacing(dp(2).toFloat(),1f)
        if(bold)it.setTypeface(Typeface.DEFAULT,Typeface.BOLD)
        attach(it)
    }
    private fun LinearLayout.button(s:String,primary:Boolean=false,weight:Float=0f,click:()->Unit)=Button(this@MainActivity).also{
        it.text=s;it.isAllCaps=false;it.textSize=14f;it.setTextColor(if(primary)white else green)
        it.background=rect(if(primary)green else Color.rgb(226,242,235),10);it.minWidth=0;it.minimumWidth=0
        it.setPadding(dp(10),dp(8),dp(10),dp(8));it.minHeight=dp(44);it.minimumHeight=dp(44)
        it.setOnClickListener{safe(click)};attach(it,weight)
    }
    private fun LinearLayout.field(hint:String,value:String="",number:Boolean=false,multi:Boolean=false)=EditText(this@MainActivity).also{
        it.hint=hint;it.setText(value);it.textSize=16f;it.setTextColor(ink);it.setHintTextColor(muted)
        it.inputType=if(number)InputType.TYPE_CLASS_NUMBER else InputType.TYPE_CLASS_TEXT or if(multi)InputType.TYPE_TEXT_FLAG_MULTI_LINE else 0
        it.minLines=if(multi)3 else 1;it.maxLines=if(multi)7 else 1
        attach(it)
    }
    private fun LinearLayout.row(block:LinearLayout.()->Unit){
        val row=LinearLayout(this@MainActivity);row.orientation=LinearLayout.HORIZONTAL;row.gravity=Gravity.CENTER_VERTICAL
        attach(row);row.block()
    }
    private fun LinearLayout.card(title:String,block:LinearLayout.()->Unit){
        val panel=LinearLayout(this@MainActivity);panel.orientation=LinearLayout.VERTICAL
        panel.background=rect(white);panel.setPadding(dp(15),dp(13),dp(15),dp(13))
        attach(panel);if(title.isNotEmpty())panel.label(title,18,ink,true);panel.block()
    }
    private fun safe(block:()->Unit){try{block()}catch(e:Exception){toast(e.message?:"操作失败")}}
    private fun background(work:()->Unit){
        io.execute{
            try{work()}catch(e:Exception){val msg=e.message?:"操作失败";lan.warn(msg);toast(msg)}
            catch(_:OutOfMemoryError){toast("图片过大，可用内存不足")}
        }
    }
    private fun present(gen:Int=generation,work:()->Unit){ui.post{if(!isDestroyed&&gen==generation)safe(work)}}
    private fun confirm(title:String,tip:String,ok:()->Unit){
        AlertDialog.Builder(this).setTitle(title).setMessage(tip).setNegativeButton("取消",null)
            .setPositiveButton("确认"){_,_->safe(ok)}.show()
    }
    override fun onCreate(saved:Bundle?){
        super.onCreate(saved)
        window.statusBarColor=green;window.navigationBarColor=Color.rgb(243,248,246)
        root=LinearLayout(this).apply{orientation=LinearLayout.VERTICAL;setPadding(dp(16),dp(16),dp(16),dp(28))}
        scroll=ScrollView(this).apply{setBackgroundColor(Color.rgb(243,248,246));addView(root)}
        setContentView(scroll)
        root.label("LanClip",27,green,true);root.label("正在启动节点…")
        pending=if(saved==null)intent else null
        background{
            lan.start()
            present{ready=true;if(lan.group!=null)startNode();render();consume()}
        }
    }
    override fun onNewIntent(i:Intent){super.onNewIntent(i);setIntent(i);pending=i;consume()}
    override fun onResume(){
        super.onResume()
        app.active=true
        app.statusListener={if(ready){if(!configuring&&currentPort!=lan.port)render() else if(screen=="设备")updatePeerList() else update()}}
        if(ready){if(screen=="权限"||screen=="历史"||currentPort!=lan.port)render() else update()}
    }
    override fun onPause(){app.active=false;app.statusListener=null;super.onPause()}
    override fun onWindowFocusChanged(focus:Boolean){
        super.onWindowFocusChanged(focus)
        if(focus&&ready){consume();suggest()}
    }
    override fun onRequestPermissionsResult(code:Int,permissions:Array<out String>,results:IntArray){
        super.onRequestPermissionsResult(code,permissions,results)
        if(code==31&&screen=="权限"&&ready)render()
    }
    private fun update(){
        val g=lan.group?:return
        val s=g.status()
        val paused=s.getBoolean("paused")
        summary?.text="${s.getString("name")}  ·  ${if(paused)"已暂停" else "同步中"}\n端口 ${g.port}    ${s.getInt("online")} 台在线    ${if(g.web())"管理页已启用" else "管理页已关闭"}"
        pauseButton?.text=if(paused)"恢复同步" else "暂停同步"
    }
    private fun show(tab:String){screen=tab;render()}
    private fun render(){
        generation++
        currentPort=lan.port
        peerPanel=null;summary=null;suggestion=null;pauseButton=null;root.removeAllViews();scroll.scrollTo(0,0)
        root.label("LanClip",28,green,true)
        val g=lan.group
        if(g==null){setup();return}
        summary=root.label("",15,muted)
        val nav=HorizontalScrollView(this).apply{isHorizontalScrollBarEnabled=false}
        val bar=LinearLayout(this)
        for(tab in listOf("剪切板","历史","设备","设置","权限","日志"))bar.button(tab,screen==tab){show(tab)}
        nav.addView(bar);root.attach(nav)
        when(screen){
            "剪切板"->home(g)
            "历史"->history(g)
            "设备"->peers(g)
            "设置"->settings(g)
            "权限"->guide()
            else->root.card("最近警告与错误"){
                val msg=label("读取中…",14)
                background{val text=lan.logs();present{msg.text=text.ifBlank{"暂无警告或错误"}}}
                button("刷新"){render()}
            }
        }
        update();suggest()
    }
    private fun setup(){
        root.label("在同一局域网内同步文本与图片",16,muted)
        root.card("设置同步组"){
            if(lan.errorText.isNotBlank())label(lan.errorText,15,Color.rgb(169,53,46))
            var create=lan.port==0
            var random=0
            val hint=label("组端口 · 10000–49151",14,muted)
            val code=field("五位组端口",if(create)"" else lan.port.toString(),number=true)
            code.textSize=28f
            val help=label("",14,muted)
            val submit=button("确认",true){
                val p=code.text.toString().toIntOrNull()?:error(PORT_RANGE_MSG)
                require(p in 10000..49151){PORT_RANGE_MSG}
                val auto=create&&p==random
                if(!configuring){
                    configuring=true
                    background{
                        try{
                            try{lan.configure(p)}catch(e:Exception){if(auto)lan.configure(lan.randomPort())else throw e}
                            startNode()
                            ui.post{
                                configuring=false
                                if(!isDestroyed){
                                    toast("已加入组端口 ${lan.port}")
                                    show("权限");consume()
                                    if(Build.VERSION.SDK_INT>=33&&!canNotify())requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS),31)
                                }
                            }
                        }catch(e:Exception){ui.post{configuring=false};throw e}
                    }
                }
            }
            fun mode(isNew:Boolean){
                create=isNew;random=0
                hint.text=if(create)"创建新组 · 可手动修改端口" else "加入已有组 · 输入对方的端口"
                help.text=if(create)"在其他设备加入同一组端口即可互通。" else "请填写第一台设备上显示的五位端口号。"
                submit.text=if(create)"创建同步组" else "加入同步组"
                if(create)background{val p=lan.randomPort();present{if(create){random=p;code.setText(p.toString())}}}
                else code.setText(if(lan.port==0)"" else lan.port.toString())
            }
            row{
                button("新建 / 换号",weight=1f){mode(true)}
                button("加入已有组",weight=1f){mode(false)}
            }
            label("仅限可信局域网。端口仅用于分组，同组设备能读取剪切板和修改设置。",13,muted)
            mode(create)
        }
    }
    private fun home(g:Group){
        suggestion=root.button("发现新内容 · 点击发送",true){sendClipboard()}.apply{visibility=View.GONE}
        root.card("发送"){
            button("发送当前剪切板",true){sendClipboard()}
            val box=field("输入纯文本",multi=true)
            row{
                button("选择图片",weight=1f){
                    startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).setType("image/*").addCategory(Intent.CATEGORY_OPENABLE),42)
                }
                button("发送文本",true,1f){val value=box.text.toString();dispatch{g.text(value)}}
            }
        }
        root.card("本机控制"){
            pauseButton=button("暂停同步"){background{g.local("paused",!g.status().getBoolean("paused"));present{update()}}}
            button("启用管理页"){g.enable();render();address(g)}
            if(g.web())button("立即关闭管理页"){g.enable(false);render()}
            label("管理页在设置的空闲时间后自动关闭。安卓后台不会自动读取剪切板。",13,muted)
        }
        if(!canNotify())root.button("通知未授权 · 查看权限指引"){show("权限")}
    }
    private fun address(g:Group){
        background{
            val ips=NetworkInterface.getNetworkInterfaces().toList().flatMap{it.inetAddresses.toList()}.filter{it is java.net.Inet4Address&&!it.isLoopbackAddress}
            val urls=ips.joinToString("\n"){"http://${it.hostAddress}:${g.port}/"}.ifBlank{"http://127.0.0.1:${g.port}/"}
            present{AlertDialog.Builder(this).setTitle("管理页已启用").setMessage(urls).setPositiveButton("知道了",null).show()}
        }
    }
    private fun dispatch(send:()->Delivery){
        background{
            val d=send()
            if(screen=="历史")present{render()}
            toast(d.feedback());present{suggestion?.visibility=View.GONE;update()}
        }
    }
    private fun clipboard()=getSystemService(ClipboardManager::class.java).primaryClip
    private fun suggest(){
        val button=suggestion?:return
        if(!hasWindowFocus()||!ready||pending!=null)return
        val g=lan.group?:return
        val clip=runCatching{clipboard()}.getOrNull()
        val item=clip?.takeIf{it.itemCount>0}?.getItemAt(0)
        val hash=g.status().sub("current").optString("hash")
        val hasNew=when{
            item==null->false
            item.uri!=null->clip.description.hasMimeType("image/*")&&item.uri.lastPathSegment!="$hash.png"
            !item.text.isNullOrEmpty()->sha(item.text.toString())!=hash
            else->false
        }
        button.visibility=if(hasNew&&g.sending())View.VISIBLE else View.GONE
    }
    private fun sendClipboard(){
        val g=lan.current()
        val clip=clipboard()?:error("未读取到剪切板，请在前台重试")
        val item=clip.getItemAt(0)
        val uri=item.uri
        if(uri!=null&&clip.description.hasMimeType("image/*"))dispatch{sendUri(g,uri)}
        else{
            val text=item.text?.toString()?:error("剪切板没有纯文本或图片")
            dispatch{g.text(text)}
        }
    }
    @Suppress("DEPRECATION")
    private fun consume(){
        if(!ready||!hasWindowFocus())return
        val g=lan.group?:return
        val i=pending?:return
        pending=null
        setIntent(Intent(this,MainActivity::class.java).setAction(OPEN))
        safe{
            when(i.action){
                SEND->{startNode();sendClipboard()}
                TILE->{startNode();if(g.settings().sub("devices").sub(g.id).field("tile","send")=="open")show("剪切板") else sendClipboard()}
                COPY->{val k=JSONObject(i.getStringExtra("key")?:"{}");copy(g,k)}
                Intent.ACTION_SEND->{
                    val uri=i.getParcelableExtra<Uri>(Intent.EXTRA_STREAM)
                    if(uri!=null&&i.type?.startsWith("image/")==true)dispatch{sendUri(g,uri)}
                    else{val s=i.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString()?:error("没有可分享的文本");dispatch{g.text(s)}}
                }
            }
        }
    }
    @Deprecated("Platform callback")
    override fun onActivityResult(request:Int,result:Int,data:Intent?){
        super.onActivityResult(request,result,data)
        if(request==42&&result==RESULT_OK)data?.data?.let{uri->dispatch{sendUri(lan.current(),uri)}}
    }
    private fun copy(g:Group,key:JSONObject){
        background{val r=g.find(key);present{app.copyRecord(r);toast("已写入剪切板")}}
    }
    private fun history(g:Group){
        val gen=generation
        root.row{
            button("刷新",weight=1f){render()}
            button("清空全组历史",weight=1f){confirm("清空历史","所有设备的历史和图片都将删除。"){background{g.remove();page=0;present{render()}}}}
        }
        background{
            val result=g.history(page)
            val items=result.getJSONArray("items").items()
            val devices=g.settings().sub("devices")
            present(gen){
                val total=result.getInt("total")
                if(items.isEmpty()&&page>0){page--;render();return@present}
                if(total==0)root.label("暂无历史记录")
                for(r in items){
                    val device=devices.optJSONObject(r.getString(ORIGIN))?.field("name","组内设备")?:"组内设备"
                    root.card(""){
                        label(device+" · "+DateFormat.getDateTimeInstance(DateFormat.SHORT,DateFormat.SHORT).format(Date(r.getLong(AT))),13,muted)
                        if(r.has(IMAGE)){
                            val hash=r.getString(IMAGE);val preview=ImageView(this@MainActivity)
                            preview.adjustViewBounds=true;preview.maxHeight=dp(140);attach(preview)
                            background{val bmp=thumbnail(g.db,hash);present(gen){preview.setImageBitmap(bmp)}}
                            button("保存到相册"){background{album(g,hash);toast("已保存到 Pictures/LanClip")}}
                        }else label(r.getString("text")).maxLines=5
                        row{
                            button("复制",weight=1f){copy(g,r)}
                            button("重发",weight=1f){dispatch{g.resend(r)}}
                            button("分享",weight=1f){share(g,r)}
                            button("删除",weight=1f){confirm("删除此条记录？","删除会同步到所有设备。"){background{g.remove(r);present{render()}}}}
                        }
                    }
                }
                root.row{
                    if(page>0)button("上一页",weight=1f){page--;render()}
                    if(total>(page+1)*20)button("下一页",weight=1f){page++;render()}
                }
            }
        }
    }
    private fun share(g:Group,k:JSONObject){
        background{
            val r=g.find(k);val send=Intent(Intent.ACTION_SEND)
            if(r.has(IMAGE)){
                send.type="image/png";send.putExtra(Intent.EXTRA_STREAM,pngUri(g.port,r.getString(IMAGE)))
                send.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }else{send.type="text/plain";send.putExtra(Intent.EXTRA_TEXT,r.getString("text"))}
            present{startActivity(Intent.createChooser(send,"分享剪切板"))}
        }
    }
    private var peerPanel:LinearLayout?=null
    private fun updatePeerList(){
        update()
        val g=lan.group?:return
        val panel=peerPanel?:return
        val peers=g.peerList().items()
        panel.removeAllViews()
        if(peers.isEmpty())panel.label("暂未发现其他设备",14,muted)
        for(p in peers){
            panel.label(p.optString("name",p.getString("host"))+" · "+if(p.optBoolean("online"))"在线" else "离线",16,ink,true)
            panel.label(p.optString("platform")+"  "+p.getString("host"),14,muted)
            if(!p.optBoolean("online")&&p.optLong("last")>0)
                panel.label("上次在线 "+DateFormat.getDateTimeInstance().format(Date(p.getLong("last"))),13,muted)
        }
    }
    private fun peers(g:Group){
        root.card("组内设备"){
            peerPanel=LinearLayout(this@MainActivity).apply{orientation=LinearLayout.VERTICAL}
            attach(checkNotNull(peerPanel))
            updatePeerList()
            button("刷新设备"){g.refresh();render()}
        }
        root.card("手动添加节点"){
            val ip=field("对方 IPv4 地址")
            button("保存并连接",true){g.add(ip.text.toString().trim());toast("已保存，正在连接");render()}
        }
    }
    private fun settings(g:Group){
        val doc=g.settings()
        root.card("本机组端口"){
            val port=field("10000–49151",g.port.toString(),true)
            button("修改组端口"){
                val p=port.text.toString().toIntOrNull()?:error(PORT_RANGE_MSG)
                confirm("切换到组端口 $p","其他设备也需手动修改端口。不同组分别保存设置和历史。"){
                    background{lan.configure(p);present{render()}}
                }
            }
            button(if(g.web())"关闭管理页" else "启用管理页"){g.enable(!g.web());render();if(g.web())address(g)}
        }
        root.card("全组设置"){form(g,doc.sub("global"),null)}
        val devices=doc.sub("devices")
        for(id in devices.keys().asSequence().sortedBy{it!=g.id}){
            val f=devices.getJSONObject(id)
            root.card(f.field("name",id.take(8))+" · "+f.field("platform","")+(if(id==g.id)"（本机）" else "")){form(g,f,id)}
        }
    }
    private fun LinearLayout.form(g:Group,f:JSONObject,id:String?){
        val diff=obj()
        val reads=mutableListOf<()->Unit>()
        fun flag(k:String,title:String,def:Boolean){
            val before=f.flag(k,def)
            val box=CheckBox(this@MainActivity).apply{text=title;isChecked=before;buttonTintList=ColorStateList.valueOf(green)}
            attach(box);reads+={if(box.isChecked!=before)diff.put(k,box.isChecked)}
        }
        fun number(k:String,title:String,def:Int){
            label(title,14,muted)
            val before=f.num(k,def)
            val input=field(title,before.toString(),true)
            reads+={val n=input.text.toString().toIntOrNull()?:error("请填写$title");if(n!=before)diff.put(k,n)}
        }
        fun pick(k:String,title:String,options:List<Pair<String,String>>){
            label(title,14,muted)
            val before=f.field(k,options.first().first)
            val spinner=Spinner(this@MainActivity)
            spinner.adapter=ArrayAdapter(this@MainActivity,android.R.layout.simple_spinner_dropdown_item,options.map{it.second})
            spinner.setSelection(options.indexOfFirst{it.first==before}.coerceAtLeast(0));attach(spinner)
            reads+={val v=options[spinner.selectedItemPosition].first;if(v!=before)diff.put(k,v)}
        }
        if(id==null){
            flag("images","同步图片",true)
            number("text_limit","文本上限（字节）",MAX_TEXT)
            number("image_limit","图片上限（字节）",MAX_IMAGE)
            number("history_limit","历史保留条数",50)
            number("cache_limit","图片缓存上限（字节）",32*1024*1024)
        }else{
            val win=f.field("platform","")=="windows"
            val before=f.field("name","")
            val name=field("设备名称",before)
            reads+={val s=name.text.toString().trim();if(s!=before)diff.put("name",s)}
            flag("paused","暂停同步",false);flag("startup","开机自启",win)
            pick("direction","同步方向",listOf("both" to "双向","receive" to "只接收","send" to "只发送"))
            number("web_minutes","管理页超时（分钟）",10)
            if(win)flag("tray_notify","托盘通知",true)else{
                flag("buttons","通知栏按钮",true)
                pick("tile","快捷磁贴",listOf("send" to "发送剪切板","open" to "打开应用"))
            }
        }
        button("保存设置",true){
            diff.keys().asSequence().toList().forEach{diff.remove(it)}
            reads.forEach{it()}
            if(diff.length()>0){
                g.patch(if(id==null)obj("global" to diff) else obj("devices" to obj(id to diff)))
                toast("已保存，将同步到组内设备");render()
            }else toast("没有更改")
        }
    }
    private fun guide(){
        val guide=getSharedPreferences("guide",0)
        fun detail(){startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS,Uri.parse("package:$packageName")))}
        root.card("通知和前台服务"){
            label(if(canNotify())"通知已允许，可使用状态栏按钮和接收预览。" else "通知未允许，后台复制提示和操作按钮可能不可用。",14,muted)
            button("通知设置"){
                if(Build.VERSION.SDK_INT>=33&&!canNotify()&&shouldShowRequestPermissionRationale(Manifest.permission.POST_NOTIFICATIONS))
                    requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS),31)
                else startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE,packageName))
            }
            label("使用已连接设备类型前台服务，未持有唤醒锁。",13,muted)
        }
        root.card("电池和自启动"){
            val free=getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)
            label(if(free)"电池优化已豁免" else "尚未豁免电池优化，息屏时接收可能延迟。")
            button("电池优化设置"){startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))}
            val enabled=lan.current().status().optBoolean("startup")
            label(if(enabled)"已请求开机自启，厂商授权需手动确认。" else "开机自启未启用，可在设置中按设备开启。")
            button(if(enabled)"关闭开机自启" else "开启开机自启"){lan.current().local("startup",!enabled);render()}
            label("小米 · 设置 → 应用设置 → 授权管理 → 自启动管理，允许 LanClip；省电策略选择无限制。\n三星 · 设置 → 电池 → 后台使用限制 → 从不自动休眠的应用，添加 LanClip。不同系统版本的名称可能略有不同。",14,muted)
            button("应用详情"){detail()}
        }
        root.card("快捷设置磁贴"){
            label(if(guide.getBoolean("tile",false))"已添加磁贴" else "未确认添加。下拉快捷设置，点编辑，添加「LanClip 发送」。",14,muted)
            if(Build.VERSION.SDK_INT>=33)button("添加快捷磁贴"){
                getSystemService(StatusBarManager::class.java).requestAddTileService(ComponentName(this@MainActivity,SendTile::class.java),
                    "LanClip 发送",Icon.createWithResource(this@MainActivity,R.drawable.ic_clip),mainExecutor){result->
                    if(result==StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ADDED||result==StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ALREADY_ADDED){
                        guide.edit().putBoolean("tile",true).apply();render()
                    }else toast("请从快捷设置的编辑面板手动添加")
                }
            }
            button("返回剪切板",true){show("剪切板")}
        }
    }
}
