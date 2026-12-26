# LanClip 开发指南

## 准备环境

Windows x64 使用 Go 1.23 以上。Android 采用 JDK 17 或 21、Android SDK Platform 34、Build Tools 34.0.0、Gradle 8.7、AGP 8.5.2 和 Kotlin 1.9.24。设置 JAVA_HOME 和 ANDROID_HOME，确保 go 在 PATH。Gradle Wrapper 位于 android 目录，首次使用需下载已声明的构建工具与 Kotlin 标准库，已缓存可用 -Offline。默认由同一份 web 目录生成两端资产。应用无云服务或常驻辅助进程。

在 Windows 的 PowerShell 中进入仓库根目录。首次构建 Android 需要联网。以下命令可按需单独执行。

```powershell
# 编译 Windows 版，同时运行 Go 测试与 vet
.\build.ps1 -Target Windows
# 只打包 Android 版，已有完整缓存时可追加 -Offline
.\build.ps1 -Target Android
# 生成离线演示页
.\preview\build.ps1
```

输出文件分别为 `dist/LanClip.exe`、`dist/LanClip.apk` 和 `dist/LanClip-preview.html`。直接运行 `.\build.ps1` 会依次处理 Windows 和 Android。

如只需要编译 Windows 程序，可在仓库根目录直接执行以下命令。

```powershell
New-Item -ItemType Directory -Force -Path dist | Out-Null
go build -trimpath -ldflags="-s -w -H=windowsgui" -o dist/LanClip.exe .
```

## Android 签名

Android 子项目也可单独执行 `.\android\gradlew.bat -p android assembleRelease`。

APK 位于 android/build/outputs/apk/release/LanClip-release.apk。release 构建启用 R8 和资源压缩。默认使用 Android 工具的调试签名配置。正式长期分发应在构建环境中提供 LANCLIP_STORE（密钥库绝对路径）、LANCLIP_STORE_PASSWORD、LANCLIP_ALIAS、LANCLIP_KEY_PASSWORD。不要将密钥写进项目或分发包。升级同一安装必须使用相同签名，切换签名可能需要先卸载并丢失本机数据。

**公开发布前**，请在仓库外保存正式密钥库并离线备份。发布时使用固定的正式签名，不要把默认调试签名的 APK 当作正式版上传。请在每次发布新版本前更新 `android/build.gradle` 中的版本信息。

## 网页和图标

直接打开 `web/index.html` 可查看示例数据，地址末尾追加 `#setup` 可查看首次配组页面。`web/` 由两端共用，`preview/` 只用于离线演示。

源码包含图标资源，正常编译无需额外工具。若要修改图标，请编辑 `icons/LanClip.svg`，保留图层标识。准备 Node.js、sharp 和 `go install github.com/akavel/rsrc@v0.10.2` 安装的 rsrc 后，运行 `.\icons\build.ps1` 生成 Windows 资源、Android 前景和单色图、网页标志及独立图标文件，再重新打包两端和离线预览。

仓库保留 `lanclip_windows_amd64.syso`，以便 Go 直接链接 Windows 图标。Android 的前景与单色资源、网页内嵌标志也由同一份 SVG 生成。

## 测试

常规检查可单独运行 `go test ./...` 和 `go vet ./...`。请先确认未设置下文用于专项测试的环境变量。

普通测试仅使用临时目录和回环地址。10 分钟测量另行开启，不操作系统剪切板或注册表。

```powershell
$env:LANCLIP_IDLE='1'
go test -v -count=1 -run TestIdleTenMinutes -timeout=12m ./internal/core
Remove-Item Env:LANCLIP_IDLE
```

跨端测试会修改测试组的设备设置并清空测试历史。只可使用全新的隔离 Android 模拟器，选择空闲测试组端口，临时启用管理页。下例用 25775，模拟器需要能从 10.0.2.2 到达主机回环地址。ADB 转发仅为实验室桥接所用，实际部署使用单一组端口。

```powershell
adb -s emulator-5584 forward tcp:49175 tcp:25775
$env:LANCLIP_ANDROID_PORT='25775'
go test -count=1 -v -run TestAndroidInteroperability ./internal/core
Remove-Item Env:LANCLIP_ANDROID_PORT
adb -s emulator-5584 forward --remove tcp:49175
```

在独立进程运行 Windows 原生剪切板测试时，先设置环境变量 LANCLIP_PRIVATE_STATION=1，再运行 go test -v -count=1 -run '^TestPrivateStationClipboard$' ./internal/win。该测试要求新建非交互窗口站，创建失败会显示 SKIP，表示原生剪切板未测。
