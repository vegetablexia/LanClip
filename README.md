<p align="center">
  <img src="icons/LanClip.svg" width="88" height="88" alt="LanClip 图标">
</p>
<h1 align="center">LanClip</h1>
<p align="center">在 Windows 和 Android 之间，通过局域网直接同步文本和图片。</p>
<p align="center">
  <a href="docs/USAGE.md">使用指南</a> · <a href="docs/DEVELOPMENT.md">构建与测试</a> · <a href="docs/PROTOCOL.md">同步协议</a> · <a href="LICENSE">MIT</a>
</p>

![LanClip 管理页中的像素城市](docs/assets/skyline.png)

在电脑上复制一张截图，在手机上打开历史记录就能查看。手机上复制的文字，可以通过「LanClip 发送」快捷磁贴发回电脑。设备之间直接通信，无需账号或云端中转。

> [!WARNING]
> **仅在可信的私人局域网使用。** 同步协议为明文，未启用身份认证。组端口只用于分组，知道端口且可访问设备的其他人也可能读取或修改剪切板历史和设置。请勿开放公网端口。复制密码、验证码等敏感信息前先暂停同步。

## 快速开始

1. 准备一台 Windows x64 电脑和一部 Android 10 或更高版本的手机，连接到可互访的同一局域网。可按[构建指南](docs/DEVELOPMENT.md)生成 `LanClip.exe` 和 `LanClip.apk`。
2. 在电脑上启动 `LanClip.exe`，通过浏览器创建同步组，记下五位端口号。在可信专用网络上允许应用使用对应的 TCP 和 UDP 端口。
3. 安装并打开手机应用，选择「加入已有组」，填写相同的组端口。需要接收通知时，请授予通知权限。
4. 在电脑复制一段示例文字，在手机历史中查看。反向发送时，在手机复制文字后点「LanClip 发送」，也可以通过系统分享发送给 LanClip。

只想看界面？下载完整源码，双击 [web/index.html](web/index.html) 打开离线预览。预览使用示例数据，刷新后重置，点击「复制」仍会写入本机剪切板。

## 日常使用

| 场景 | 操作 |
| --- | --- |
| 电脑自动发送 | Windows 托盘程序监听复制事件，可从托盘菜单暂停同步。 |
| 手机主动发送 | 使用快捷磁贴、通知按钮、应用内按钮或系统分享。后台写入受限时，可在历史中手动复制。 |
| 查看记录 | 双击托盘图标或在手机启用管理页，查看文本、预览 PNG、重发或删除记录。删除操作会同步到组内设备。 |
| 设备暂时离线 | 重新连接后自动补齐仍有设备保留的记录。可调整历史条数和图片缓存上限。 |
| 自动发现失败 | 在设备列表中手动添加对方的局域网 IPv4 地址，并检查防火墙和路由器的客户端隔离设置。 |

## 项目目录

| 路径 | 用途 |
| --- | --- |
| [internal/core](internal/core) | Go 同步逻辑、设备发现、存储和 HTTP 接口 |
| [internal/win](internal/win) | Windows 托盘、剪切板和图片格式转换 |
| [android](android) | Kotlin 客户端、后台服务与系统集成 |
| [web](web) · [preview](preview) | 两端共用的管理页与离线演示 |
| [icons](icons) | 应用图标原稿和资源生成脚本 |
| [docs](docs) | 使用方法、构建步骤、同步协议和第三方声明 |

欢迎提交问题和改进。请先阅读[贡献指南](CONTRIBUTING.md)，分享日志或截图前请移除真实剪切板内容和设备信息。

## 许可证

LanClip 项目代码采用 [MIT 许可证](LICENSE)。随源码提供的 Gradle Wrapper 采用 [Apache License 2.0](docs/third-party/Apache-2.0.txt)，另见 [Gradle 声明](docs/third-party/Gradle-NOTICE.txt)。
