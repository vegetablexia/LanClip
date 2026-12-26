# LanClip 1 互通协议

## 传输与标识

设备在同一 IPv4 局域网内使用相同的 10000–49151 端口。UDP 发现和 TCP HTTP/1.1 用同号端口。首次配置时 Windows 单独临时监听回环随机端口，确认后关闭。Android 在原生界面配组。组间数据目录独立，切换组不导入旧组记录。协议全程明文、无认证，端口只分组。不要暴露到公网或不可信网络。

设备 ID 为 16 字节随机值的小写十六进制。时间单位为 Unix 毫秒。所有 JSON 均为 UTF-8，字段名区分大小写，整数使用十进制。JSON POST 设置 `Content-Type: application/json`，PNG 使用 `image/png`。客户端给出 Content-Length，不使用分块上传，支持长连接。HTTP 成功码 200，错误为 4xx 或 5xx，JSON 错误含 error。管理页关闭时可直接返回 404。

### 发现

发送端使用已绑定的 UDP 组端口向 255.255.255.255 的同号端口宣告。接收端检查 app、源端口和非本机 ID，使用数据包来源 IP；新设备立即收到一次单播回复并触发补同步。示例中的摘要仅演示形状。

```json
{"app":"lanclip","id":"00112233445566778899aabbccddeeff","platform":"windows","summary":"e3b0c44298fc1c14","settings_version":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}
```

summary 的输入为各正数版本按来源 ID 升序排列的 `ID:十进制序号\n` 拼接串，取 SHA-256 小写 hex 前 16 个字符。首分钟每 3 秒发送，之后每分钟一次。没有新消息约 185 秒视为离线。约 5 分钟一次兜底补同步；Android 息屏宣告间隔约 3 分钟，兜底约 15 分钟，亮屏或网络恢复立即对齐。失败按 2 秒开始指数退避，加 0–25% 随机延迟，上限约 5 分钟。手动指定 IP 的节点通过 sync 的 manual 字段相互记忆地址。无线客户端隔离可能同时阻断广播和直连。

## 记录

唯一键 K 为 `{"origin_device_id":"00112233445566778899aabbccddeeff","origin_seq":1}`。每台设备每组独立递增，持久化预留序号区间，异常退出后允许跳号。中继保持原键。文本示例为三个 UTF-8 字节。

```json
{"origin_device_id":"00112233445566778899aabbccddeeff","origin_seq":1,"created_at":1735689600000,"type":"text","mime_type":"text/plain","size":3,"hash":"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad","text":"abc"}
```

* 图片记录用 type=image、mime_type=image/png，去掉 text，image_hash 与 hash 均为 PNG 字节的 SHA-256 小写 hex。size 为二进制字节数。纯文本最多 262144 字节，PNG 最多 16777216 字节，额外限制 33554432 像素。
* 墓碑为 K 加 created_at、type=tombstone，单删带 target（目标 K），清空带 clear_before（含此时刻）。先到的墓碑也会阻止之后到达的旧记录。清空不主动改写系统剪切板。普通历史受条数和图片容量限制，墓碑与版本独立保留。
* 以 (created_at, origin_seq, origin_device_id) 字典序较大者更新剪切板。相同键只接受一次，当前内容哈希相同不重复广播。明确重发使用新键、时间和 resend=true。Windows 事件合并窗口 130 毫秒。补同步完成后只尝试写入最新胜者。

## 节点 HTTP 接口

JSON 请求共用 `{"app":"lanclip","from":"设备ID","platform":"android"}`，返回共用 app、from、platform，字段合并在同一层。客户端同时发送 X-Lanclip-App 和 X-Lanclip-From。JSON 请求必须带 app，二进制接口必须带 X-Lanclip-App。暂停和方向仅阻断剪切板通道，设置仍可到达。单节点最多两路并发出站，同一对端串行。

| 方法与路径 | 字段及行为 |
|---|---|
| POST /peer/push | records 数组，最多 50 条文本、墓碑或本地已有文件的图片元数据 |
| HEAD /peer/image/{hash} | 已有 PNG 返回 200，否则 404。命中只推元数据 |
| POST /peer/push-image | X-Lanclip-From 放直接发送节点 ID，X-Lanclip-Record 放无填充 Base64URL 编码的 UTF-8 记录 JSON。主体是 PNG 原始字节，按长度和哈希校验后落盘 |
| GET /peer/image/{hash} | 按哈希流式读取 PNG |
| POST /peer/settings | settings 为带时戳的设置文档，按字段合并 |
| POST /peer/sync | 交换版本、设置和缺少的记录，详见下文 |

sync 请求带 versions、settings_version，可选 settings、manual、offer、skip。首次联系附带自己的设置，接收方先合并设置。manual=true 表示要求互记 IP；offer=true 请求对方反向拉取一次；skip=true 仅交换设置。响应带 versions、through，按需含 settings、records、more、skip。缺省数组和对象视为空，缺省布尔值为 false。

versions 响应是各来源已知的最大序号，through 是各来源确认处理到的连续位置。乱序记录先记入 extra，不让较新推送掩盖中间空洞。请求 versions 从本机 through 开始，服务端按来源 ID 再按序号排序筛选更高序号。每批最多 50 条、约 24 MiB，图片按实际体积计入预算，响应只含元数据。客户端拉取缺失 PNG，成功处理后按本页记录提高临时游标，more 为真则继续。全批完成后才合并对方 through，允许越过已淘汰记录和预留跳号。失败后重新从已确认位置请求。超出所有在线副本保留窗口的内容无法恢复。

## 设置文档

```json
{"version":"摘要","global":{"images":{"value":true,"at":1735689600000,"by":"00112233445566778899aabbccddeeff"}},"devices":{"00112233445566778899aabbccddeeff":{"name":{"value":"Desk","at":1735689600001,"by":"00112233445566778899aabbccddeeff"}}}}
```

每个字段独立比较 (at,by)，较大者胜。设置版本为每个字段生成一行 `g/字段名:at:by\n` 或 `设备ID/字段名:at:by\n`，按行升序拼接后计算 SHA-256 小写 hex。键使用 ASCII，不包含冒号、斜杠或换行。未知字段值和其他设备的设置保留转发。未设置的字段使用以下默认值。

| 范围 | 字段与取值 |
|---|---|
| global | images=true，text_limit=262144，image_limit=16777216，history_limit=50（1–1000），cache_limit=33554432（最大 512 MiB），容量均为字节 |
| devices.<id> | name 采用系统名，platform 为 windows 或 android，paused=false，direction=both（send 只发、receive 只收），web_minutes=10（1–1440） |
| Windows | startup=true，tray_notify=true |
| Android | startup=false，buttons=true，tile=send（open 仅打开） |

## 管理 HTTP 接口

首次 Windows 配置仅允许静态页、status、random、setup。配置后启用管理页才开放静态文件和 /api。GET 页面资源为 /、/style.css、/app.js。自动刷新带 `X-Lanclip-Poll: 1`，不延长会话。主动操作续期。前端可见时每 4 秒刷新状态，不可见时停止。以下路径统一以 /api 为前缀。

| 请求 | 含义 |
|---|---|
| GET /status、/peers、/settings、/logs | 节点状态和当前摘要、对端数组、设置文档、日志对象 text |
| GET /random | 返回本机 TCP 和 UDP 均空闲的 port |
| POST /setup | mode=create 或 join、port，自动生成的组号可带 random=true；响应带实际 port |
| POST /port、/peers | 分别传 port 整数、host IPv4 字符串 |
| GET /history?page=0 | 返回 total 和 items，每页 20 条，仅预览文本和图片元数据 |
| GET /history/image/{hash} | 读取单张 PNG |
| POST /history/delete、/resend | 主体为 K |
| POST /send、/send-image | 前者传 type=text 及 text，后者为 PNG；响应 sent 是提交到的队列数，0 也可能表示去重 |
| POST /settings | 仅传变更字段的值，如 `{"global":{"images":false},"devices":{"00112233445566778899aabbccddeeff":{"paused":true}}}` |
| POST /pause、/resume、/clear、/webui/close | 发送空 JSON 对象，分别暂停、恢复、全组清空、关闭本机管理页 |

## 存储

config.json 保存设备标识和端口。groups/端口/state.json 保存设置、版本、预留序号、墓碑、手动地址、当前摘要和用于淘汰的精简索引，索引不含正文。history.jsonl 首行为 `{"format":1}`，余下每行一条记录。写入追加，淘汰积累到阈值或显式删除时整理。images/{hash}.png 可被多条记录引用。Android 另有按需生成的缩略图。启动和发现不解析历史正文。

### 重复提交

Android 的管理接口 send 和 send-image 另返回布尔字段 duplicate。重复提交当前内容时返回 HTTP 200，sent 为 0，duplicate 为 true。已见过的对等记录再次推送也返回成功。删除或清空后重新复制相同内容会分配新键，原有删除标记依然有效。
