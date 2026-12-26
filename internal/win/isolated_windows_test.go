package win

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"lanclip/internal/core"
)

// This opt-in test must be run on its own in a fresh test process. A private,
// noninteractive window station owns a separate clipboard. Never fall back to
// the user's station, even if the sandbox denies one of the Win32 calls.
func TestPrivateStationClipboard(t *testing.T) {
	if os.Getenv("LANCLIP_PRIVATE_STATION") != "1" {
		t.Skip("requires a dedicated Win32 test process")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	call := func(name string, args ...uintptr) uintptr {
		t.Helper()
		v, _, e := user.NewProc(name).Call(args...)
		if v == 0 {
			t.Fatalf("%s: %v", name, e)
		}
		return v
	}
	original := call("GetProcessWindowStation")
	tid, _, _ := kernel.NewProc("GetCurrentThreadId").Call()
	priorDesk := call("GetThreadDesktop", tid)
	// CWF_CREATE_ONLY prevents reusing a shared station. No screen or exit rights are needed.
	stationName := wide("LanClipTests-" + core.ID())
	ws, _, err := user.NewProc("CreateWindowStationW").Call(ptr(stationName), 1, 0x003F, 0)
	runtime.KeepAlive(stationName)
	if ws == 0 {
		t.Skipf("private station unavailable, no clipboard access: %v", err)
	}
	if ws == original {
		t.Fatal("expected an isolated station")
	}
	defer user.NewProc("CloseWindowStation").Call(ws)
	call("SetProcessWindowStation", ws)
	defer user.NewProc("SetProcessWindowStation").Call(original)
	desk := call("CreateDesktopW", ptr(wide("Lab")), 0, 0, 0, 0x000f01ff, 0)
	defer user.NewProc("CloseDesktop").Call(desk)
	call("SetThreadDesktop", desk)
	defer user.NewProc("SetThreadDesktop").Call(priorDesk)
	if call("GetProcessWindowStation") != ws || call("GetThreadDesktop", tid) != desk {
		t.Fatal("station mismatch")
	}
	var flags [3]uint32
	call("GetUserObjectInformationW", ws, 1, uintptr(unsafe.Pointer(&flags[0])), unsafe.Sizeof(flags), 0)
	if flags[2]&1 != 0 {
		t.Fatal("refusing to access an interactive station")
	}
	a := &adapter{restart: call("RegisterWindowMessageW", ptr(wide("LanClip.Isolated.Restart"))), initial: true, startup: true}
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	wc := windowClass{proc: syscall.NewCallback(a.proc), instance: instance, name: wide("LanClip.Isolated." + core.ID())}
	call("RegisterClassW", uintptr(unsafe.Pointer(&wc)))
	defer user.NewProc("UnregisterClassW").Call(ptr(wc.name), instance)
	window := func() uintptr {
		return call("CreateWindowExW", 0, ptr(wc.name), ptr(wide("Lab")), 0, 0, 0, 0, 0, 0, 0, instance, 0)
	}
	a.hwnd = window()
	defer user.NewProc("DestroyWindow").Call(a.hwnd)
	sender := window()
	defer user.NewProc("DestroyWindow").Call(sender)
	a.png = call("RegisterClipboardFormatW", ptr(wide("PNG")))
	m, err := core.Open(core.Options{Dir: t.TempDir(), Name: "native-test", Bind: "127.1.1.25", Hooks: core.Hooks{Write: a.receive}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	a.m = m
	port, err := m.RandomPort()
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Configure(port); err != nil {
		t.Fatal(err)
	}
	a.watch()
	defer removeListener.Call(a.hwnd)
	pump := func(until func() bool) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for {
			var msg message
			for {
				ok, _, _ := user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
				if ok == 0 {
					break
				}
				user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
			}
			if until() {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("clipboard timeout: status=%+v log=%s", m.Status(), m.Log.Read())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	place := func(items ...part) {
		call("OpenClipboard", sender)
		defer closeClipboard.Call()
		call("EmptyClipboard")
		for _, item := range items {
			h, e := clipMem(item.data)
			if e != nil {
				t.Fatal(e)
			}
			call("SetClipboardData", item.format, h)
		}
	}
	read := func(fmt uintptr) []byte {
		call("OpenClipboard", sender)
		defer closeClipboard.Call()
		b, e := readData(fmt, core.MaxImage)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	wideText := func(s string) []byte {
		u, _ := syscall.UTF16FromString(s)
		return unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), len(u)*2)
	}
	getOwnerIsSelf := func() bool { h, _, _ := getOwner.Call(); return h == a.hwnd }
	input := "原生文本 ☕ 🌲\r\n第二行"
	place(part{cfText, wideText(input)})
	pump(func() bool { return m.Status().Current.Type == "text" })
	items, total, e := m.Node().History(0)
	if e != nil || total != 1 || len(items) != 1 || items[0].Text != input {
		t.Fatal("native text", items, total, e)
	}
	other := "传入文本 🍵"
	a.receive(core.Record{Type: "text", Text: other}, "")
	pump(getOwnerIsSelf)
	if !bytes.HasPrefix(read(cfText), wideText(other)) {
		t.Fatal("bad Unicode")
	}
	img := image.NewNRGBA(image.Rect(0, 0, 17, 11))
	img.SetNRGBA(2, 3, color.NRGBA{190, 50, 25, 100})
	var buf bytes.Buffer
	if e = png.Encode(&buf, img); e != nil {
		t.Fatal(e)
	}
	raw := buf.Bytes()
	dib, e := PNGtoDIB(raw)
	if e != nil {
		t.Fatal(e)
	}
	place(part{cfText, wideText("ignore this text")}, part{cfV5, dib}, part{a.png, raw})
	pump(func() bool { return m.Status().Current.Type == "image" })
	if _, total, e = m.Node().History(0); e != nil || total != 2 {
		t.Fatal(total, e)
	}
	path := t.TempDir() + "/clip.png"
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	a.receive(core.Record{Type: "image"}, path)
	pump(getOwnerIsSelf)
	if !bytes.HasPrefix(read(a.png), raw) || !bytes.HasPrefix(read(cfV5), dib) {
		t.Fatal("paired formats")
	}
	place(part{cfText, wideText("separator")})
	pump(func() bool { return m.Status().Current.Type == "text" })
	place(part{cfV5, dib})
	pump(func() bool { return m.Status().Current.Type == "image" })
	if _, total, e = m.Node().History(0); e != nil || total != 4 {
		t.Fatal(total, e)
	}
	if msg := m.Log.Read(); msg != "" {
		t.Fatal(msg)
	}
	t.Log("isolated Win32 station: WM_CLIPBOARDUPDATE, Unicode, mixed PNG/text, PNG + DIBV5 output, DIBV5 input, no echo")
}
