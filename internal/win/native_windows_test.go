package win

import (
	"syscall"
	"testing"
	"unsafe"
)

// Exercise Win32 bindings and moveable memory without touching the user's
// clipboard, tray or registry.
func TestNativeBindings(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 && (unsafe.Sizeof(trayIcon{}) != 976 || unsafe.Sizeof(message{}) != 48 || unsafe.Sizeof(windowClass{}) != 72) {
		t.Fatal("Win64 ABI", unsafe.Sizeof(trayIcon{}), unsafe.Sizeof(message{}), unsafe.Sizeof(windowClass{}))
	}
	for _, p := range []*syscall.LazyProc{addListener, removeListener, notify, getData, setData, openClipboard, closeClipboard, lockMem, alloc, registerFormat, moveMem, user.NewProc("CreateIcon"), advapi.NewProc("RegSetValueExW"), advapi.NewProc("RegDeleteValueW")} {
		if e := p.Find(); e != nil {
			t.Fatal(e)
		}
	}
	text := "剪切板 🍵"
	u, _ := syscall.UTF16FromString(text)
	h, e := clipMem(unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), len(u)*2))
	if e != nil {
		t.Fatal(e)
	}
	defer free.Call(h)
	p, _, e := lockMem.Call(h)
	if p == 0 {
		t.Fatal(e)
	}
	out := make([]uint16, len(u))
	moveMem.Call(uintptr(unsafe.Pointer(&out[0])), p, uintptr(len(u)*2))
	unlockMem.Call(h)
	if syscall.UTF16ToString(out) != text {
		t.Fatal("Unicode round trip failed")
	}
}
