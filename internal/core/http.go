package core

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}
func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}
func readBody(w http.ResponseWriter, r *http.Request, maxBytes int, v any) error {
	if r.ContentLength > int64(maxBytes) {
		return errors.New("请求超过大小上限")
	}
	if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
		return errors.New("需要 application/json")
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, int64(maxBytes)))
	if err := dec.Decode(v); err != nil {
		return errors.New("JSON 无效或过大")
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return errors.New("多余的请求内容")
	}
	return nil
}
func (n *Node) servePNG(w http.ResponseWriter, r *http.Request, hash string) {
	path := n.image(hash)
	f, err := os.Open(path)
	if err != nil || path == "" {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "image.png", time.Time{}, f)
}
func (n *Node) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if !strings.HasPrefix(path, "/peer/") {
		n.mu.Lock()
		enabled := !n.closed && time.Now().Before(n.webUntil)
		if enabled && r.Header.Get("X-Lanclip-Poll") != "1" {
			n.touch()
		}
		n.mu.Unlock()
		if !enabled {
			http.NotFound(w, r)
			return
		}
		n.m.admin(n, w, r)
		return
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ack := envelope{App: App, From: n.id, Platform: n.m.Platform}
	if v := r.Header.Get("X-Lanclip-App"); v != "" && v != App {
		fail(w, 400, "应用标识不匹配")
		return
	}
	if strings.HasPrefix(path, "/peer/image/") && (r.Method == "GET" || r.Method == "HEAD") {
		if r.Header.Get("X-Lanclip-App") != App {
			fail(w, 400, "应用标识不匹配")
			return
		}
		n.mu.Lock()
		canSend := n.own().CanSend()
		n.mu.Unlock()
		if r.Method == "GET" && !canSend {
			fail(w, 409, "已暂停发送")
			return
		}
		n.servePNG(w, r, strings.TrimPrefix(path, "/peer/image/"))
		return
	}
	if r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	if path == "/peer/push" || path == "/peer/push-image" {
		if !n.recving() {
			fail(w, 409, "已暂停接收")
			return
		}
	}
	if path == "/peer/push-image" {
		from := r.Header.Get("X-Lanclip-From")
		var record Record
		meta, err := base64.RawURLEncoding.DecodeString(r.Header.Get("X-Lanclip-Record"))
		if err != nil || r.Header.Get("X-Lanclip-App") != App || !validHex(from, 32) || from == n.id || json.Unmarshal(meta, &record) != nil || record.validate() != nil || record.Type != "image" || r.Header.Get("Content-Type") != "image/png" {
			fail(w, 400, "无效的图片元数据")
			return
		}
		n.mu.Lock()
		enabled := n.Settings.Global.Bool("images", true)
		limit := min(n.Settings.Global.Num("image_limit", MaxImage), n.Settings.Global.Num("cache_limit", 32<<20))
		n.mu.Unlock()
		if !enabled || record.Size > limit || int64(record.Size) != r.ContentLength {
			fail(w, 413, "图片已禁用或超过大小限制")
			return
		}
		tmp, got, err := stageImage(n.dir, r.Body, limit)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		defer os.Remove(tmp)
		if got.Hash != record.Hash || got.Size != record.Size {
			fail(w, 400, "图片哈希不匹配")
			return
		}
		if _, err = n.accept(record, tmp, from, false, true); err != nil {
			fail(w, 400, err.Error())
			return
		}
		n.observe(host, from, "", false, false)
		reply(w, 200, ack)
		return
	}
	var in envelope
	limit := 1 << 20
	if path == "/peer/push" {
		limit = MaxBatch
	}
	if err := readBody(w, r, limit, &in); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if in.App != App || !validHex(in.From, 32) || in.From == n.id {
		fail(w, 400, "应用标识或设备 ID 不匹配")
		return
	}
	switch path {
	case "/peer/push":
		if len(in.Records) > MaxRecords {
			fail(w, 413, "单批超过 50 条")
			return
		}
		for _, record := range in.Records {
			if _, err := n.accept(record, "", in.From, false, true); err != nil {
				fail(w, 400, err.Error())
				return
			}
		}
		n.observe(host, in.From, in.Platform, false, false)
	case "/peer/settings", "/peer/sync":
		n.merge(in.Settings, in.From)
		n.observe(host, in.From, in.Platform, in.Manual, in.Offer)
		if path == "/peer/sync" {
			out, err := n.batch(in)
			if err != nil {
				fail(w, 500, err.Error())
				return
			}
			reply(w, 200, out)
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	reply(w, 200, ack)
}
func (m *Manager) admin(n *Node, w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if m.Node() != n {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == "GET" {
		switch path {
		case "/", "/app.js", "/style.css":
			if m.Web == nil {
				http.NotFound(w, r)
				return
			}
			if path == "/app.js" {
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			}
			if path == "/style.css" {
				w.Header().Set("Content-Type", "text/css; charset=utf-8")
			}
			http.FileServerFS(m.Web).ServeHTTP(w, r)
			return
		case "/api/status":
			reply(w, 200, m.Status())
			return
		case "/api/random":
			p, err := m.RandomPort()
			if err != nil {
				fail(w, 409, err.Error())
				return
			}
			reply(w, 200, map[string]int{"port": p})
			return
		}
		if n != nil {
			switch path {
			case "/api/history":
				page, _ := strconv.Atoi(r.URL.Query().Get("page"))
				if page < 0 || page > 10000 {
					page = 0
				}
				list, count, err := n.History(page)
				if err != nil {
					fail(w, 500, err.Error())
					return
				}
				reply(w, 200, map[string]any{"items": list, "total": count})
				return
			case "/api/peers":
				reply(w, 200, n.Peers())
				return
			case "/api/settings":
				reply(w, 200, n.SettingsDoc())
				return
			case "/api/logs":
				reply(w, 200, map[string]string{"text": m.Log.Read()})
				return
			}
			if strings.HasPrefix(path, "/api/history/image/") {
				n.servePNG(w, r, strings.TrimPrefix(path, "/api/history/image/"))
				return
			}
		}
		http.NotFound(w, r)
		return
	}
	if r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	var result = map[string]any{"ok": true}
	var err error
	if n == nil && path == "/api/setup" || n != nil && path == "/api/port" {
		var body struct {
			Mode   string
			Port   int
			Random bool
		}
		if err = readBody(w, r, 1024, &body); err == nil {
			if n == nil && body.Mode != "create" && body.Mode != "join" {
				fail(w, 400, "请选择新建或加入")
				return
			}
			err = m.Configure(body.Port)
			if err != nil && n == nil && body.Random && body.Mode == "create" {
				if body.Port, err = m.RandomPort(); err == nil {
					err = m.Configure(body.Port)
				}
			}
			result["port"] = body.Port
		}
	} else if n == nil {
		http.NotFound(w, r)
		return
	} else {
		switch path {
		case "/api/peers":
			var body struct{ Host string }
			if err = readBody(w, r, 1024, &body); err == nil {
				err = n.Add(body.Host)
			}
		case "/api/settings":
			var p Patch
			if err = readBody(w, r, 1<<20, &p); err == nil {
				err = n.Patch(p)
			}
		case "/api/send":
			var body struct{ Type, Text string }
			if err = readBody(w, r, 2<<20, &body); err == nil {
				if body.Type != "text" {
					err = errors.New("仅支持纯文本")
				} else {
					result["sent"], err = n.Text(body.Text)
				}
			}
		case "/api/send-image":
			if r.Header.Get("Content-Type") != "image/png" || r.ContentLength > int64(n.limit()) {
				err = errors.New("需要符合大小限制的 PNG")
			} else {
				result["sent"], err = n.Image(r.Body)
			}
		case "/api/history/delete", "/api/resend":
			var k Key
			if err = readBody(w, r, 2048, &k); err == nil {
				if path == "/api/resend" {
					result["sent"], err = n.Resend(k)
				} else {
					err = n.Remove(&k)
				}
			}
		case "/api/pause", "/api/resume":
			err = n.Local("paused", path == "/api/pause")
		case "/api/clear":
			err = n.Remove(nil)
		case "/api/webui/close":
			n.disable()
		default:
			http.NotFound(w, r)
			return
		}
	}
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	reply(w, 200, result)
}
