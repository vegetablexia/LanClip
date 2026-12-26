package win

import (
	"errors"
	"os"
	"syscall"
	"unsafe"

	"lanclip/internal/core"
)

var (
	openClipboard  = user.NewProc("OpenClipboard")
	closeClipboard = user.NewProc("CloseClipboard")
	emptyClipboard = user.NewProc("EmptyClipboard")
	getData        = user.NewProc("GetClipboardData")
	setData        = user.NewProc("SetClipboardData")
	getOwner       = user.NewProc("GetClipboardOwner")
	hasFormat      = user.NewProc("IsClipboardFormatAvailable")
	addListener    = user.NewProc("AddClipboardFormatListener")
	removeListener = user.NewProc("RemoveClipboardFormatListener")
	registerFormat = user.NewProc("RegisterClipboardFormatW")
	alloc          = kernel.NewProc("GlobalAlloc")
	free           = kernel.NewProc("GlobalFree")
	lockMem        = kernel.NewProc("GlobalLock")
	unlockMem      = kernel.NewProc("GlobalUnlock")
	sizeMem        = kernel.NewProc("GlobalSize")
	moveMem        = kernel.NewProc("RtlMoveMemory")
)

const (
	cfText = 13
	cfDIB  = 8
	cfV5   = 17
)

func readData(format uintptr, limit int) ([]byte, error) {
	h, _, e := getData.Call(format)
	if h == 0 {
		return nil, e
	}
	n, _, _ := sizeMem.Call(h)
	if n == 0 || n > uintptr(limit) {
		return nil, errors.New("剪切板内容超过限制或为空")
	}
	p, _, e := lockMem.Call(h)
	if p == 0 {
		return nil, e
	}
	defer unlockMem.Call(h)
	data := make([]byte, n)
	moveMem.Call(uintptr(unsafe.Pointer(&data[0])), p, n)
	return data, nil
}
func clipMem(data []byte) (uintptr, error) {
	h, _, e := alloc.Call(0x42, uintptr(len(data)))
	if h == 0 {
		return 0, e
	}
	p, _, e := lockMem.Call(h)
	if p == 0 {
		free.Call(h)
		return 0, e
	}
	moveMem.Call(p, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	unlockMem.Call(h)
	return h, nil
}
func (a *adapter) watch() {
	if ok, _, e := addListener.Call(a.hwnd); ok == 0 {
		a.m.Log.Warn("注册剪切板监听失败，稍后重试 %v", e)
		setTimer.Call(a.hwnd, 1, 5000, 0)
	}
}
func (a *adapter) read() {
	n := a.m.Node()
	if n == nil || n.Status().Paused {
		return
	}
	if owner, _, _ := getOwner.Call(); owner == a.hwnd {
		return
	}
	if ok, _, _ := openClipboard.Call(a.hwnd); ok == 0 {
		a.readRetries++
		if a.readRetries <= 8 {
			setTimer.Call(a.hwnd, 2, 35, 0)
		} else {
			a.m.Log.Warn("剪切板被占用，读取失败")
		}
		return
	}
	a.serial.Add(1)
	a.readRetries = 0
	var data []byte
	var err error
	var format uintptr
	for _, v := range []uintptr{a.png, cfV5, cfDIB, cfText} {
		if v == 0 {
			continue
		}
		if has, _, _ := hasFormat.Call(v); has == 0 {
			continue
		}
		format = v
		limit := 128<<20 + 2048
		if v == cfText {
			limit = 2*core.MaxText + 16
		} else if v == a.png {
			limit = core.MaxImage + 16
		}
		data, err = readData(v, limit)
		break
	}
	closeClipboard.Call()
	if err != nil {
		a.problem(err)
		return
	}
	if len(data) == 0 {
		return
	}
	if format == cfText {
		n.Copied(syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&data[0])), len(data)/2)), nil)
		return
	}
	if format != a.png {
		gen := a.serial.Load()
		go func() {
			out, e := DIBtoPNG(data)
			if e != nil {
				a.problem(e)
				return
			}
			if a.serial.Load() == gen {
				n.Copied("", out)
			}
		}()
	} else {
		n.Copied("", data)
	}
}

type part struct {
	format uintptr
	data   []byte
}
type prepared struct {
	parts      []part
	generation uint64
}

func (a *adapter) receive(r core.Record, path string) {
	gen := a.serial.Add(1)
	go func() {
		w := prepared{generation: gen}
		if r.Type == "text" {
			v, e := syscall.UTF16FromString(r.Text)
			if e != nil {
				a.problem(e)
				return
			}
			w.parts = []part{{cfText, unsafe.Slice((*byte)(unsafe.Pointer(&v[0])), len(v)*2)}}
		} else {
			png, err := os.ReadFile(path)
			if err != nil {
				a.problem(err)
				return
			}
			dib, err := PNGtoDIB(png)
			if err != nil {
				a.problem(err)
				return
			}
			w.parts = []part{{a.png, png}, {cfV5, dib}}
		}
		a.mu.Lock()
		if a.serial.Load() == gen {
			a.pending = &w
			a.post(wmWrite)
		}
		a.mu.Unlock()
	}()
}
func (a *adapter) write() {
	a.mu.Lock()
	w := a.pending
	if w == nil || w.generation != a.serial.Load() {
		a.pending = nil
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()
	if ok, _, _ := openClipboard.Call(a.hwnd); ok == 0 {
		if a.writeRetries < 10 {
			a.writeRetries++
			setTimer.Call(a.hwnd, 3, 40, 0)
			return
		}
		a.problem(errors.New("写入时剪切板被占用"))
	} else {
		if ok, _, e := emptyClipboard.Call(); ok == 0 {
			a.problem(e)
		} else {
			for _, item := range w.parts {
				h, e := clipMem(item.data)
				if e != nil {
					a.problem(e)
					continue
				}
				if ok, _, err := setData.Call(item.format, h); ok == 0 {
					free.Call(h)
					a.problem(err)
				}
			}
		}
		closeClipboard.Call()
	}
	a.writeRetries = 0
	a.mu.Lock()
	if a.pending == w {
		a.pending = nil
	}
	a.mu.Unlock()
	if len(w.parts) > 1 {
		go releaseMemory()
	}
}
