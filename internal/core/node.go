package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Platform hooks only enqueue work. A callback must never call into Node synchronously.
type Hooks struct {
	Changed func()
	Warning func(string)
	Write   func(record Record, pngPath string)
}
type config struct {
	ID   string `json:"id"`
	Port int    `json:"port"`
}
type Options struct {
	Dir, Name, Platform string
	Web                 fs.FS
	Hooks               Hooks
	Bind                string // IPv4 address. Empty uses all interfaces.
	AnnounceTo          net.IP // optional unicast target for loopback tests
}
type Manager struct {
	Options
	Log *Log
	mu  sync.Mutex
	config
	node      *Node
	setup     *http.Server
	setupPort int
	conflict  string
	closed    bool
}
type Node struct {
	*store
	m                              *Manager
	port                           int
	mu                             sync.Mutex
	peers                          map[string]*peer
	tcp                            *http.Server
	listener                       net.Listener
	udp                            *net.UDPConn
	client                         *http.Client
	stop                           chan struct{}
	wake                           chan struct{}
	slots                          chan struct{}
	saveTimer, webTimer, copyTimer *time.Timer
	webUntil                       time.Time
	pending                        uint64
	pendingAt                      int64
	revision                       uint64
	closed                         bool
}
type Status struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Port     int    `json:"port"`
	Setup    bool   `json:"setup"`
	Conflict string `json:"conflict,omitempty"`
	Web      bool   `json:"web"`
	Paused   bool   `json:"paused"`
	Online   int    `json:"online"`
	Current  Record `json:"current"`
	Revision uint64 `json:"revision"`
	Startup  bool   `json:"startup"`
	Notify   bool   `json:"notify"`
}

func Open(opts Options) (*Manager, error) {
	if opts.Platform == "" {
		opts.Platform = "windows"
	}
	if opts.Name == "" {
		opts.Name = "LanClip"
	}
	if err := os.MkdirAll(opts.Dir, 0700); err != nil {
		return nil, err
	}
	m := &Manager{Options: opts, Log: NewLog(opts.Dir)}
	path := filepath.Join(opts.Dir, "config.json")
	err := getJSON(path, &m.config)
	if os.IsNotExist(err) {
		m.ID = ID()
		err = putJSON(path, m.config)
	}
	if err != nil {
		return nil, err
	}
	if !validHex(m.ID, 32) {
		return nil, errors.New("设备 ID 损坏")
	}
	if m.Port != 0 {
		if err = m.Configure(m.Port); err == nil {
			return m, nil
		}
		m.conflict = err.Error()
		m.Log.Warn("%v", err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	m.setupPort = l.Addr().(*net.TCPAddr).Port
	m.setup = server(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { m.admin(nil, w, r) }))
	go m.setup.Serve(l)
	return m, nil
}
func server(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second, WriteTimeout: 50 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 16384}
}
func (m *Manager) Node() *Node { m.mu.Lock(); defer m.mu.Unlock(); return m.node }
func (m *Manager) WebURL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.setupPort
	host := "127.0.0.1"
	if m.node != nil {
		p = m.Port
		if m.Bind != "" {
			host = m.Bind
		}
		m.node.EnableWeb()
	}
	return fmt.Sprintf("http://%s:%d/", host, p)
}
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.node == nil {
		return Status{ID: m.ID, Name: m.Name, Platform: m.Platform, Setup: true, Conflict: m.conflict, Port: m.Port, Web: true}
	}
	return m.node.Status()
}
func (m *Manager) listen(port int) (net.Listener, *net.UDPConn, error) {
	if port < 10000 || port > 49151 {
		return nil, nil, errors.New("端口范围为 10000–49151")
	}
	addr := net.JoinHostPort(m.Bind, strconv.Itoa(port))
	tcp, err := net.Listen("tcp4", addr)
	if err != nil {
		return nil, nil, fmt.Errorf("TCP 端口 %d 被占用或不可用", port)
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(m.Bind), Port: port})
	if err != nil {
		tcp.Close()
		return nil, nil, fmt.Errorf("UDP 端口 %d 被占用或不可用", port)
	}
	return tcp, udp, nil
}
func (m *Manager) RandomPort() (int, error) {
	for i := 0; i < 128; i++ {
		port := 10000 + rand.IntN(39152)
		l, u, err := m.listen(port)
		if err == nil {
			l.Close()
			u.Close()
			return port, nil
		}
	}
	return 0, errors.New("找不到可用端口")
}
func (m *Manager) Configure(port int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("程序已退出")
	}
	if m.node != nil && port == m.Port {
		return nil
	}
	tcp, udp, err := m.listen(port)
	if err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			tcp.Close()
			udp.Close()
		}
	}()
	d, err := loadStore(filepath.Join(m.Dir, "groups", strconv.Itoa(port)), m.ID, m.Name, m.Platform, m.Log)
	if err != nil {
		return err
	}
	if port != m.Port {
		cfg := config{m.ID, port}
		if err = putJSON(filepath.Join(m.Dir, "config.json"), cfg); err != nil {
			return err
		}
		m.config = cfg
	}
	n := &Node{store: d, m: m, port: port, udp: udp, peers: map[string]*peer{}, stop: make(chan struct{}), wake: make(chan struct{}, 1), slots: make(chan struct{}, 2)}
	dial := &net.Dialer{Timeout: 3 * time.Second}
	if m.Bind != "" {
		dial.LocalAddr = &net.TCPAddr{IP: net.ParseIP(m.Bind)}
	}
	n.client = &http.Client{Timeout: 35 * time.Second, Transport: &http.Transport{DialContext: dial.DialContext, MaxIdleConnsPerHost: 2, IdleConnTimeout: 90 * time.Second, DisableCompression: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	n.tcp = server(n)
	n.listener = tcp
	if m.node != nil {
		m.node.close()
	}
	if m.setup != nil {
		go m.setup.Shutdown(context.Background())
		m.setup = nil
	}
	m.node = n
	m.conflict = ""
	success = true
	go n.tcp.Serve(tcp)
	go n.receiveUDP()
	go n.schedule()
	n.changed()
	return nil
}
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	if m.setup != nil {
		m.setup.Close()
	}
	if m.node != nil {
		m.node.close()
	}
	m.Log.Flush()
}
func (n *Node) close() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	n.closed = true
	close(n.stop)
	n.udp.Close()
	// Release the port before returning even if Serve has not started yet.
	// Active handlers (notably /api/port) still need to send their response.
	n.listener.Close()
	go n.tcp.Shutdown(context.Background())
	n.client.CloseIdleConnections()
	for _, t := range []*time.Timer{n.saveTimer, n.webTimer, n.copyTimer} {
		if t != nil {
			t.Stop()
		}
	}
	n.Reserved = n.next
	if err := n.save(); err != nil {
		n.log.Warn("写入状态失败 %v", err)
	}
}
func (n *Node) changed() {
	if fn := n.m.Hooks.Changed; fn != nil {
		fn()
	}
}
func (n *Node) dirty() {
	if n.closed || n.saveTimer != nil {
		return
	}
	n.saveTimer = time.AfterFunc(180*time.Millisecond, func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.saveTimer = nil
		if !n.closed {
			if err := n.save(); err != nil {
				n.log.Warn("写入状态失败 %v", err)
			}
		}
	})
}
func (n *Node) Status() Status {
	n.mu.Lock()
	defer n.mu.Unlock()
	f := n.own()
	s := Status{ID: n.id, Name: f.Str("name", n.m.Name), Platform: n.m.Platform, Port: n.port, Web: time.Now().Before(n.webUntil), Paused: f.Bool("paused", false), Startup: f.Bool("startup", true), Notify: f.Bool("tray_notify", true), Current: n.Latest, Revision: n.revision}
	for _, p := range n.peers {
		if p.Online {
			s.Online++
		}
	}
	return s
}
func (n *Node) EnableWeb() { n.mu.Lock(); defer n.mu.Unlock(); n.touch() }
func (n *Node) touch() {
	n.webUntil = time.Now().Add(time.Duration(n.own().Num("web_minutes", 10)) * time.Minute)
	if n.webTimer != nil {
		n.webTimer.Stop()
	}
	n.webTimer = time.AfterFunc(time.Until(n.webUntil), func() {
		n.mu.Lock()
		expired := !time.Now().Before(n.webUntil)
		n.mu.Unlock()
		if expired {
			debug.FreeOSMemory()
		}
	})
}
func (n *Node) disable() {
	n.mu.Lock()
	n.webUntil = time.Time{}
	if n.webTimer != nil {
		n.webTimer.Stop()
	}
	n.mu.Unlock()
	go debug.FreeOSMemory()
}
func (n *Node) SettingsDoc() Settings { n.mu.Lock(); defer n.mu.Unlock(); return n.Settings.clone() }
func (n *Node) Local(k string, v any) error {
	return n.Patch(Patch{Devices: map[string]map[string]any{n.id: {k: v}}})
}
func (n *Node) Patch(p Patch) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return errors.New("同步组已切换")
	}
	changed, err := n.Settings.patch(p, n.id)
	if changed {
		n.settingsChanged("")
	}
	return err
}
func (n *Node) settingsChanged(from string) {
	n.revision++
	if n.webUntil.After(time.Now()) {
		n.touch()
	}
	n.dirty()
	n.changed()
	for _, p := range n.peers {
		if p.Online {
			p.settings = p.settings || p.ID != from
			p.sync = true
			n.signal(p)
		}
	}
}
func (n *Node) merge(s *Settings, from string) {
	if s == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.closed && n.Settings.merge(*s) {
		n.settingsChanged(from)
	}
}
func (n *Node) limit() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.Settings.Global.Num("image_limit", MaxImage)
}
func (n *Node) recving() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return !n.closed && n.own().CanReceive()
}
func (n *Node) Text(s string) (int, error) {
	if len(s) == 0 || strings.ContainsRune(s, 0) {
		return 0, errors.New("请输入纯文本")
	}
	if len(s) > MaxText {
		return 0, errors.New("文本超过 256 KB")
	}
	return n.accept(Record{Type: "text", Text: s, Hash: digest([]byte(s)), MIME: "text/plain", Size: len(s)}, "", "", false, true)
}
func (n *Node) Image(src io.Reader) (int, error) {
	tmp, r, err := stageImage(n.dir, src, n.limit())
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp)
	defer debug.FreeOSMemory()
	return n.accept(r, tmp, "", false, true)
}

// Clipboard events use a trailing debounce. No history or sequence is allocated for superseded events.
func (n *Node) Copied(text string, png []byte) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed || !n.own().CanSend() {
		return
	}
	n.pending++
	gen := n.pending
	n.pendingAt = time.Now().UnixMilli()
	if n.copyTimer != nil {
		n.copyTimer.Stop()
	}
	n.copyTimer = time.AfterFunc(130*time.Millisecond, func() {
		n.mu.Lock()
		cancel := gen != n.pending || n.closed
		if gen == n.pending {
			n.copyTimer = nil
			n.pendingAt = 0
		}
		n.mu.Unlock()
		if cancel {
			return
		}
		var err error
		if len(png) > 0 {
			_, err = n.Image(bytes.NewReader(png))
		} else if text != "" {
			_, err = n.Text(text)
		}
		if err != nil {
			n.log.Warn("%s", err)
			if n.m.Hooks.Warning != nil {
				n.m.Hooks.Warning(err.Error())
			}
		}
	})
}
func (n *Node) Remove(k *Key) error {
	r := Record{Type: "tombstone", Target: k}
	if k != nil && !k.valid() {
		return errors.New("记录标识无效")
	}
	_, err := n.accept(r, "", "", true, false)
	return err
}
func (n *Node) Resend(k Key) (int, error) {
	n.mu.Lock()
	r, err := n.find(k)
	n.mu.Unlock()
	if err != nil {
		return 0, err
	}
	return n.accept(r, "", "", true, true)
}
func (n *Node) accept(r Record, tmp, from string, force, apply bool) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return 0, errors.New("同步组已切换")
	}
	local := from == ""
	if local && !n.own().CanSend() || !local && !n.own().CanReceive() {
		return 0, errors.New("同步已暂停或方向不允许")
	}
	if !local {
		if err := r.validate(); err != nil {
			return 0, err
		}
		if r.ID == n.id || n.seen(r.Key) {
			return 0, nil
		}
	}
	g := n.Settings.Global
	if r.Type == "image" && (!g.Bool("images", true) || r.Size > g.Num("image_limit", MaxImage) || r.Size > g.Num("cache_limit", 32<<20)) || r.Type == "text" && r.Size > g.Num("text_limit", MaxText) {
		if !local {
			n.mark(r.Key)
			n.dirty()
			return 0, nil
		}
		return 0, errors.New("图片同步已关闭或内容超过设置上限")
	}
	duplicate := r.Type != "tombstone" && r.Hash == n.Latest.Hash && !force && !r.Resend && !n.deleted(n.Latest)
	if local {
		if duplicate {
			return 0, nil
		}
		if force && r.Type != "tombstone" {
			r.Resend = true
		}
		if err := n.assign(&r); err != nil {
			return 0, err
		}
		if r.Type == "tombstone" && r.Target == nil {
			r.Clear = r.At
		}
		if err := r.validate(); err != nil {
			return 0, err
		}
	}
	if r.Type == "tombstone" {
		n.tomb(r)
		n.trim(&r)
	} else if !n.deleted(r) {
		if !duplicate {
			if r.Type == "image" {
				if !n.has(r.Hash) {
					if tmp == "" {
						return 0, errors.New("图片未缓存")
					}
					if err := os.Rename(tmp, n.image(r.Hash)); err != nil {
						return 0, err
					}
				}
			}
			if err := n.appendLine(r); err != nil {
				return 0, err
			}
			n.trim(nil)
		}
		if r.newer(n.Latest) {
			n.Latest = r
			n.Latest.Text = ""
			if !local && apply && !duplicate && r.At >= n.pendingAt && n.m.Hooks.Write != nil {
				n.pending++
				n.m.Hooks.Write(r, n.image(r.Image))
			}
		}
	}
	n.mark(r.Key)
	n.revision++
	n.dirty()
	if r.Type == "tombstone" {
		if err := n.save(); err != nil {
			return 0, err
		}
	}
	if n.Dead >= max(32, len(n.Index)) || r.Type == "tombstone" {
		if err := n.compact(); err != nil {
			n.log.Warn("历史整理失败 %v", err)
		}
	}
	sent := 0
	if n.own().CanSend() && (apply || local && r.Type == "tombstone") {
		for _, p := range n.peers {
			if (p.Online || p.connecting) && p.ID != from && !p.ready {
				// A record may arrive after this peer took its initial snapshot.
				// Offer a fresh pull after the settings handshake, without queueing the payload.
				p.sync = true
				p.offer = true
				n.signal(p)
				continue
			}
			if p.Online && p.ID != from && p.ready && n.Settings.Devices[p.ID].CanReceive() {
				if len(p.q) < 8 {
					p.q = append(p.q, r)
				} else {
					p.sync = true
					p.offer = true
				}
				n.signal(p)
				sent++
			}
		}
	}
	return sent, nil
}
func (n *Node) History(page int) ([]Record, int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := []Record{}
	want := map[Key]bool{}
	for i := len(n.Index) - 1 - page*20; i >= 0 && len(want) < 20; i-- {
		want[n.Index[i].Key] = true
	}
	err := n.scan(func(r Record) bool {
		if want[r.Key] {
			r.Text = preview(r.Text)
			out = append(out, r)
		}
		return true
	})
	sort.Slice(out, func(i, j int) bool { return out[i].newer(out[j]) })
	return out, len(n.Index), err
}
