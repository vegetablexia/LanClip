package core

import (
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func counters(t *testing.T) (time.Duration, float64, float64) {
	t.Helper()
	self, _ := syscall.GetCurrentProcess()
	var start, end, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(self, &start, &end, &kernel, &user); err != nil {
		t.Fatal(err)
	}
	var mem struct {
		Size, Faults                                                                         uint32
		Peak, Working, PeakPaged, Paged, PeakNonPaged, NonPaged, Pagefile, PeakFile, Private uintptr
	}
	mem.Size = uint32(unsafe.Sizeof(mem))
	ok, _, err := syscall.NewLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo").Call(uintptr(self), uintptr(unsafe.Pointer(&mem)), uintptr(mem.Size))
	if ok == 0 {
		t.Fatal(err)
	}
	return time.Duration((uint64(user.HighDateTime+kernel.HighDateTime)<<32)+uint64(user.LowDateTime)+uint64(kernel.LowDateTime)) * 100, float64(mem.Working) / (1 << 20), float64(mem.Private) / (1 << 20)
}
func TestIdleTenMinutes(t *testing.T) {
	if os.Getenv("LANCLIP_IDLE") != "1" {
		t.Skip("set LANCLIP_IDLE=1 to run the ten-minute measurement")
	}
	dst := net.ParseIP("127.0.0.84")
	m, err := Open(Options{Bind: "127.0.0.83", Name: "Bench", Dir: t.TempDir(), AnnounceTo: dst})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	port, err := m.RandomPort()
	if err != nil {
		t.Fatal(err)
	}
	sink, err := net.ListenUDP("udp4", &net.UDPAddr{IP: dst, Port: port})
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	if err = m.Configure(port); err != nil {
		t.Fatal(err)
	}
	m.WebURL()
	snap := func() map[string]string {
		files := map[string]string{}
		filepath.WalkDir(m.Dir, func(p string, d fs.DirEntry, e error) error {
			if e == nil && !d.IsDir() {
				fi, _ := d.Info()
				files[d.Name()] = fmt.Sprint(fi.Size(), fi.ModTime().UnixNano())
			}
			return nil
		})
		return files
	}
	debug.FreeOSMemory()
	base := snap()
	start := time.Now()
	cpu, ws, priv := counters(t)
	deadline := start.Add(600*time.Second + time.Second)
	sink.SetReadDeadline(deadline)
	count, total := 0, 0
	var buf [2048]byte
	for {
		n, addr, err := sink.ReadFromUDP(buf[:])
		if err != nil {
			if !os.IsTimeout(err) {
				t.Error(err)
			}
			break
		}
		if addr.Port != port {
			t.Fatal("unexpected UDP source port")
		}
		count++
		total += n
	}
	elapsed := time.Since(start)
	end, ws2, priv2 := counters(t)
	changed := !reflect.DeepEqual(base, snap())
	t.Logf("start=%s elapsed=%v CPU=%v (%.5f%% of one core) working=%.2f->%.2f MiB private=%.2f->%.2f MiB port=%d UDP=%d packets/%d payload bytes files changed=%t web=%t", start.Format(time.RFC3339), elapsed, end-cpu, 100*float64(end-cpu)/float64(elapsed), ws, ws2, priv, priv2, port, count, total, changed, m.Status().Web)
	if changed || count < 28 || count > 32 || m.Status().Web {
		t.Fail()
	}
}
