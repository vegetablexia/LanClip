package win

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"lanclip/internal/core"
)

var (
	user      = syscall.NewLazyDLL("user32.dll")
	kernel    = syscall.NewLazyDLL("kernel32.dll")
	shell     = syscall.NewLazyDLL("shell32.dll")
	advapi    = syscall.NewLazyDLL("advapi32.dll")
	setTimer  = user.NewProc("SetTimer")
	killTimer = user.NewProc("KillTimer")
	post      = user.NewProc("PostMessageW")
	def       = user.NewProc("DefWindowProcW")
	notify    = shell.NewProc("Shell_NotifyIconW")
)

const (
	wmTray = 0x8001 + iota
	wmUpdate
	wmWrite
	wmProblem
)

type point struct{ x, y int32 }
type message struct {
	hwnd    uintptr
	msg     uint32
	w, l    uintptr
	time    uint32
	pt      point
	private uint32
}
type windowClass struct {
	style                              uint32
	proc                               uintptr
	extraClass, extraWindow            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
}
type trayIcon struct {
	size                uint32
	hwnd                uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, mask         uint32
	info                [256]uint16
	timeout             uint32
	title               [64]uint16
	infoFlags           uint32
	guid                [16]byte
	balloon             uintptr
}
type adapter struct {
	m                         *core.Manager
	hwnd, png, restart        uintptr
	tray                      trayIcon
	last                      string
	startup, initial          bool
	mu                        sync.Mutex
	serial                    atomic.Uint64
	pending                   *prepared
	warning                   string
	readRetries, writeRetries int
}

func releaseMemory()        { debug.FreeOSMemory() }
func wide(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func ptr(p *uint16) uintptr { return uintptr(unsafe.Pointer(p)) }
func put(dst []uint16, s string) {
	clear(dst)
	a, _ := syscall.UTF16FromString(s)
	copy(dst[:len(dst)-1], a)
}
func box(s string) { user.NewProc("MessageBoxW").Call(0, ptr(wide(s)), ptr(wide("LanClip")), 0x40) }
func open(s string) {
	v, _, _ := shell.NewProc("ShellExecuteW").Call(0, ptr(wide("open")), ptr(wide(s)), 0, 0, 1)
	if v <= 32 {
		box("请手动打开 " + s)
	}
}
func (a *adapter) post(msg uintptr) { post.Call(a.hwnd, msg, 0, 0) }
func (a *adapter) problem(err error) {
	a.m.Log.Warn("%v", err)
	a.mu.Lock()
	a.warning = err.Error()
	a.mu.Unlock()
	a.post(wmProblem)
}
func (a *adapter) balloon(s string) {
	if !a.m.Status().Notify && !a.m.Status().Setup {
		return
	}
	item := a.tray
	item.flags = 16
	item.infoFlags = 1
	put(item.info[:], s)
	put(item.title[:], "LanClip")
	notify.Call(1, uintptr(unsafe.Pointer(&item)))
}
func autostart(on bool) error {
	var h syscall.Handle
	path := wide(`Software\Microsoft\Windows\CurrentVersion\Run`)
	if e := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, path, 0, syscall.KEY_SET_VALUE, &h); e != nil {
		return e
	}
	defer syscall.RegCloseKey(h)
	key := wide("LanClip")
	if !on {
		code, _, _ := advapi.NewProc("RegDeleteValueW").Call(uintptr(h), ptr(key))
		if code != 0 && code != 2 {
			return syscall.Errno(code)
		}
		return nil
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	val, e := syscall.UTF16FromString(`"` + exe + `"`)
	if e != nil {
		return e
	}
	code, _, _ := advapi.NewProc("RegSetValueExW").Call(uintptr(h), ptr(key), 0, syscall.REG_SZ, uintptr(unsafe.Pointer(&val[0])), uintptr(2*len(val)))
	if code != 0 {
		return syscall.Errno(code)
	}
	return nil
}
func (a *adapter) update() {
	s := a.m.Status()
	if !s.Setup && (!a.initial || a.startup != s.Startup) {
		if e := autostart(s.Startup); e != nil {
			a.problem(fmt.Errorf("无法修改开机自启 %v", e))
		}
		a.startup = s.Startup
		a.initial = true
	}
	tip := fmt.Sprintf("LanClip  ·  %d  ·  %d 台在线", s.Port, s.Online)
	if s.Setup {
		tip = "LanClip  ·  等待配置"
	} else if s.Paused {
		tip += "  ·  已暂停"
	}
	if a.last == tip {
		return
	}
	action := uintptr(1)
	if a.last == "" {
		action = 0
	}
	put(a.tray.tip[:], tip)
	ok, _, _ := notify.Call(action, uintptr(unsafe.Pointer(&a.tray)))
	if ok != 0 {
		a.last = tip
	} else {
		setTimer.Call(a.hwnd, 4, 3000, 0)
	}
}
func (a *adapter) menu() {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	defer user.NewProc("DestroyMenu").Call(menu)
	s := a.m.Status()
	add := func(id uintptr, label string, check bool) {
		flags := uintptr(0)
		if check {
			flags = 8
		}
		if id == 0 {
			flags = 0x800
		}
		user.NewProc("AppendMenuW").Call(menu, flags, id, ptr(wide(label)))
	}
	add(1, "打开管理页", false)
	if !s.Setup {
		add(2, fmt.Sprintf("查看组端口  %d", s.Port), false)
		add(0, "", false)
		add(3, "暂停同步", s.Paused)
		add(4, "开机自启", s.Startup)
	}
	add(0, "", false)
	add(5, "打开日志", false)
	add(6, "打开程序文件夹", false)
	add(7, "退出", false)
	var p point
	user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
	user.NewProc("SetForegroundWindow").Call(a.hwnd)
	cmd, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(p.x), uintptr(p.y), 0, a.hwnd, 0)
	n := a.m.Node()
	switch cmd {
	case 1:
		open(a.m.WebURL())
	case 2:
		box(fmt.Sprintf("组端口 %d\n请在其他设备上输入同一端口。", s.Port))
	case 3:
		if n != nil {
			if e := n.Local("paused", !s.Paused); e != nil {
				a.problem(e)
			}
		}
	case 4:
		if n != nil {
			if e := n.Local("startup", !s.Startup); e != nil {
				a.problem(e)
			}
		}
	case 5:
		a.m.Log.Flush()
		f, e := os.OpenFile(a.m.Log.Path(), os.O_CREATE|os.O_APPEND, 0600)
		if e == nil {
			f.Close()
			open(a.m.Log.Path())
		} else {
			a.problem(e)
		}
	case 6:
		exe, _ := os.Executable()
		open(filepath.Dir(exe))
	case 7:
		user.NewProc("PostQuitMessage").Call(0)
	}
}
func (a *adapter) proc(hwnd, msg, w, l uintptr) uintptr {
	if a.m != nil {
		switch msg {
		case a.restart:
			a.last = ""
			a.update()
		case wmUpdate:
			a.update()
		case wmWrite:
			a.write()
		case wmProblem:
			a.mu.Lock()
			s := a.warning
			a.mu.Unlock()
			a.balloon(s)
		case wmTray:
			switch l {
			case 0x203:
				open(a.m.WebURL())
			case 0x205:
				a.menu()
			}
		case 0x31d:
			killTimer.Call(hwnd, 2)
			a.readRetries = 0
			a.read()
		case 0x113:
			killTimer.Call(hwnd, w)
			switch w {
			case 1:
				a.watch()
			case 2:
				a.read()
			case 3:
				a.write()
			case 4:
				a.update()
			}
		case 0x218:
			if w == 18 || w == 7 {
				if n := a.m.Node(); n != nil {
					n.Refresh()
				}
			}
		case 0x16:
			if w != 0 {
				a.m.Close()
				user.NewProc("PostQuitMessage").Call(0)
			}
		case 0x10:
			user.NewProc("PostQuitMessage").Call(0)
			return 0
		}
	}
	v, _, _ := def.Call(hwnd, msg, w, l)
	return v
}
func icon(instance uintptr) uintptr {
	const (
		iconResource  = 1 // First resource group generated by icons/build.ps1
		imageIcon     = 1
		smCXSmallIcon = 49
		smCYSmallIcon = 50
	)
	metrics := user.NewProc("GetSystemMetrics")
	width, _, _ := metrics.Call(smCXSmallIcon)
	height, _, _ := metrics.Call(smCYSmallIcon)
	h, _, _ := user.NewProc("LoadImageW").Call(instance, iconResource, imageIcon, width, height, 0)
	if h == 0 {
		// Run destroys the handle on shutdown, so copy the shared system icon.
		shared, _, _ := user.NewProc("LoadIconW").Call(0, 32512)
		h, _, _ = user.NewProc("CopyIcon").Call(shared)
	}
	return h
}

func Run(web fs.FS) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mutex, _, e := kernel.NewProc("CreateMutexW").Call(0, 0, ptr(wide(`Local\LanClip.Node.1`)))
	if mutex == 0 || e == syscall.ERROR_ALREADY_EXISTS {
		box("LanClip 已在运行，请双击托盘图标。")
		return
	}
	defer syscall.CloseHandle(syscall.Handle(mutex))
	base, e := os.UserConfigDir()
	if e != nil {
		box(e.Error())
		return
	}
	name, _ := os.Hostname()
	a := &adapter{}
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	wc := windowClass{proc: syscall.NewCallback(a.proc), instance: instance, name: wide("LanClip.Notify")}
	if ok, _, err := user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc))); ok == 0 {
		box(err.Error())
		return
	}
	hwnd, _, err := user.NewProc("CreateWindowExW").Call(0, ptr(wc.name), ptr(wide("LanClip")), 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if hwnd == 0 {
		box(err.Error())
		return
	}
	a.hwnd = hwnd
	a.png, _, _ = registerFormat.Call(ptr(wide("PNG")))
	a.restart, _, _ = user.NewProc("RegisterWindowMessageW").Call(ptr(wide("TaskbarCreated")))
	a.tray = trayIcon{size: uint32(unsafe.Sizeof(trayIcon{})), hwnd: hwnd, id: 1, flags: 7, callback: wmTray, icon: icon(instance)}
	m, e := core.Open(core.Options{Dir: filepath.Join(base, "LanClip"), Name: name, Web: web, Hooks: core.Hooks{Changed: func() { a.post(wmUpdate) }, Write: a.receive, Warning: func(s string) { a.mu.Lock(); a.warning = s; a.mu.Unlock(); a.post(wmProblem) }}})
	if e != nil {
		box(e.Error())
		return
	}
	a.m = m
	defer m.Close()
	a.update()
	a.watch()
	if s := m.Status(); s.Setup {
		if s.Conflict != "" {
			box(s.Conflict + "，请重新配置。")
		}
		open(m.WebURL())
	}
	var msg message
	for {
		r, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
	removeListener.Call(hwnd)
	notify.Call(2, uintptr(unsafe.Pointer(&a.tray)))
	user.NewProc("DestroyIcon").Call(a.tray.icon)
	user.NewProc("DestroyWindow").Call(hwnd)
}
