package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"time"
)

type PeerInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Host     string `json:"host"`
	Online   bool   `json:"online"`
	Last     int64  `json:"last"`
}
type peer struct {
	PeerInfo
	ready, sync, settings, offer bool
	connecting                   bool
	retry                        time.Time
	failures                     int
	q                            []Record
	wake                         chan struct{}
}
type announcement struct {
	App      string `json:"app"`
	ID       string `json:"id"`
	Platform string `json:"platform"`
	Summary  string `json:"summary"`
	Version  string `json:"settings_version"`
}
type envelope struct {
	App      string    `json:"app"`
	From     string    `json:"from"`
	Platform string    `json:"platform,omitempty"`
	Versions Vector    `json:"versions,omitempty"`
	Through  Vector    `json:"through,omitempty"`
	Version  string    `json:"settings_version,omitempty"`
	Settings *Settings `json:"settings,omitempty"`
	Records  []Record  `json:"records,omitempty"`
	More     bool      `json:"more,omitempty"`
	Manual   bool      `json:"manual,omitempty"`
	Offer    bool      `json:"offer,omitempty"`
	Skip     bool      `json:"skip,omitempty"`
}

func (n *Node) Peers() []PeerInfo {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := []PeerInfo{}
	for _, p := range n.peers {
		v := p.PeerInfo
		v.Name = n.Settings.Devices[v.ID].Str("name", p.Host)
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}
func poke(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}
func (n *Node) signal(p *peer) { poke(p.wake) }
func (n *Node) getPeer(host string) *peer {
	p := n.peers[host]
	if p == nil {
		p = &peer{PeerInfo: PeerInfo{Host: host}, wake: make(chan struct{}, 1)}
		n.peers[host] = p
		go n.worker(p)
	}
	return p
}
func (n *Node) manual(host string) bool {
	for _, h := range n.Manual {
		if h == host {
			return true
		}
	}
	return false
}
func (n *Node) remember(host string) {
	if !n.manual(host) {
		n.Manual = append(n.Manual, host)
		n.dirty()
	}
}
func (n *Node) Add(host string) error {
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.Equal(net.IPv4bcast) {
		return errors.New("请输入有效 IPv4 地址，不含端口")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return errors.New("同步组已切换")
	}
	n.remember(host)
	p := n.getPeer(host)
	p.sync = true
	p.offer = true
	n.signal(p)
	return nil
}
func (n *Node) observe(host, id, platform string, manual, shouldPull bool) bool {
	if id == n.id || !validHex(id, 32) {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return false
	}
	if manual {
		n.remember(host)
	}
	p := n.getPeer(host)
	fresh := !p.Online || p.ID != id
	if p.ID != id {
		p.ready = false
		p.q = nil
	}
	p.ID = id
	if platform != "" {
		p.Platform = platform
	}
	p.Online = true
	p.Last = time.Now().UnixMilli()
	p.failures = 0
	p.retry = time.Time{}
	if fresh {
		n.changed()
	}
	if fresh || shouldPull {
		p.sync = true
		n.signal(p)
	}
	return fresh
}
func (n *Node) announcement() []byte {
	n.mu.Lock()
	defer n.mu.Unlock()
	b, _ := json.Marshal(announcement{App, n.id, n.m.Platform, n.Versions.summary(), n.Settings.Version})
	return b
}
func (n *Node) receiveUDP() {
	buf := make([]byte, 2048)
	for {
		count, addr, err := n.udp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		var a announcement
		if addr.Port != n.port || json.Unmarshal(buf[:count], &a) != nil || a.App != App || a.ID == n.id || !validHex(a.ID, 32) {
			continue
		}
		n.mu.Lock()
		diff := a.Summary != n.Versions.summary() || a.Version != n.Settings.Version || len(n.Extra) > 0
		n.mu.Unlock()
		if n.observe(addr.IP.String(), a.ID, a.Platform, false, diff) {
			n.udp.WriteToUDP(n.announcement(), addr)
		}
	}
}

// One scheduler for discovery, liveness, retry deadlines and periodic anti-entropy.
func (n *Node) schedule() {
	start := time.Now()
	next := start
	fallback := start.Add(5 * time.Minute)
	n.mu.Lock()
	for _, host := range n.Manual {
		p := n.getPeer(host)
		p.sync = true
		p.offer = true
		n.signal(p)
	}
	n.mu.Unlock()
	for {
		now := time.Now()
		if !now.Before(next) {
			dst := n.m.AnnounceTo
			if n.m.Bind == "" {
				dst = net.IPv4bcast
			}
			if dst != nil {
				n.udp.WriteToUDP(n.announcement(), &net.UDPAddr{IP: dst, Port: n.port})
			}
			interval := time.Minute
			if now.Sub(start) < time.Minute {
				interval = 3 * time.Second
			}
			next = now.Add(interval)
		}
		due := !now.Before(fallback)
		if due {
			fallback = now.Add(5 * time.Minute)
		}
		deadline := next
		if fallback.Before(deadline) {
			deadline = fallback
		}
		n.mu.Lock()
		for _, p := range n.peers {
			if p.Online && now.UnixMilli()-p.Last > 185000 {
				p.Online = false
				p.ready = false
				p.q = nil
				p.retry = now
				n.changed()
			}
			if !p.retry.IsZero() {
				if !p.retry.After(now) {
					p.retry = time.Time{}
					p.sync = true
					p.offer = true
					n.signal(p)
				} else if p.retry.Before(deadline) {
					deadline = p.retry
				}
			} else if due && p.Online {
				p.sync = true
				n.signal(p)
			}
		}
		n.mu.Unlock()
		timer := time.NewTimer(time.Until(deadline))
		select {
		case <-n.stop:
			timer.Stop()
			return
		case <-n.wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}
func (n *Node) Refresh() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, p := range n.peers {
		p.sync = true
		p.offer = true
		n.signal(p)
	}
}
func (n *Node) worker(p *peer) {
	for {
		select {
		case <-n.stop:
			return
		case <-p.wake:
		}
		for {
			n.mu.Lock()
			if n.closed {
				n.mu.Unlock()
				return
			}
			var task string
			var r Record
			offer := false
			switch {
			case p.settings:
				task = "settings"
				p.settings = false
			case p.sync:
				p.connecting = true
				task = "sync"
				p.sync = false
				offer = p.offer
				p.offer = false
			case len(p.q) > 0:
				r = p.q[0]
				p.q[0] = Record{}
				p.q = p.q[1:]
				if !p.Online || !n.own().CanSend() || !n.Settings.Devices[p.ID].CanReceive() {
					n.mu.Unlock()
					continue
				}
				task = "push"
			}
			n.mu.Unlock()
			if task == "" {
				break
			}
			select {
			case <-n.stop:
				return
			case n.slots <- struct{}{}:
			}
			var err error
			switch task {
			case "settings":
				doc := n.SettingsDoc()
				_, err = n.post(p.Host, "settings", envelope{Settings: &doc})
			case "sync":
				err = n.pull(p.Host, offer)
			case "push":
				err = n.send(p.Host, r)
			}
			<-n.slots
			if err != nil {
				n.mu.Lock()
				if n.closed {
					n.mu.Unlock()
					return
				}
				p.q = nil
				p.settings = false
				if task != "sync" {
					p.sync = true
					p.offer = true
					n.mu.Unlock()
					continue
				}
				if p.Online {
					p.Online = false
					n.changed()
				}
				p.ready = false
				p.sync = false
				wait := min(240, 2<<min(p.failures, 7))
				p.retry = time.Now().Add(time.Duration(wait*1000+rand.IntN(wait*250)) * time.Millisecond)
				p.failures++
				if p.failures == 1 && n.manual(p.Host) {
					n.log.Warn("连接 %s 失败，将自动重试 %v", p.Host, err)
				}
				n.mu.Unlock()
				poke(n.wake)
				break
			}
		}
	}
}
func (n *Node) request(host, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequest(method, "http://"+net.JoinHostPort(host, strconv.Itoa(n.port))+"/peer/"+path, body)
	if err == nil {
		req.Header.Set("X-Lanclip-App", App)
		req.Header.Set("X-Lanclip-From", n.id)
	}
	return req, err
}
func (n *Node) post(host, path string, in envelope) (envelope, error) {
	var out envelope
	in.App = App
	in.From = n.id
	in.Platform = n.m.Platform
	b, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	req, err := n.request(host, "POST", path, bytes.NewReader(b))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return out, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, MaxBatch+1)).Decode(&out)
	if err == nil && (out.App != App || !validHex(out.From, 32) || out.From == n.id) {
		err = errors.New("不是同组其他设备")
	}
	return out, err
}
func (n *Node) send(host string, r Record) error {
	if r.Image != "" {
		req, err := n.request(host, "HEAD", "image/"+r.Hash, nil)
		if err != nil {
			return err
		}
		resp, err := n.client.Do(req)
		if err != nil {
			return err
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			f, err := os.Open(n.image(r.Hash))
			if err != nil {
				return err
			}
			req, err = n.request(host, "POST", "push-image", f)
			if err != nil {
				f.Close()
				return err
			}
			meta, _ := json.Marshal(r)
			req.Header.Set("Content-Type", "image/png")
			req.Header.Set("X-Lanclip-Record", base64.RawURLEncoding.EncodeToString(meta))
			req.ContentLength = int64(r.Size)
			resp, err = n.client.Do(req)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			if resp.StatusCode != 200 {
				return fmt.Errorf("HTTP %d", resp.StatusCode)
			}
			return nil
		}
	}
	_, err := n.post(host, "push", envelope{Records: []Record{r}})
	return err
}
func (n *Node) fetch(host string, r Record) (string, error) {
	if r.Image == "" || n.has(r.Image) {
		return "", nil
	}
	n.mu.Lock()
	g := n.Settings.Global
	skip := n.seen(r.Key) || n.deleted(r) || !g.Bool("images", true) || r.Size > g.Num("image_limit", MaxImage) || r.Size > g.Num("cache_limit", 32<<20)
	n.mu.Unlock()
	if skip {
		return "", nil
	}
	req, err := n.request(host, "GET", "image/"+r.Image, nil)
	if err != nil {
		return "", err
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.ContentLength > int64(r.Size) {
		return "", errors.New("远端 PNG 不可用")
	}
	tmp, got, err := stageImage(n.dir, resp.Body, r.Size)
	if err != nil {
		return "", err
	}
	if got.Hash != r.Hash || got.Size != r.Size {
		os.Remove(tmp)
		return "", errors.New("PNG 校验失败")
	}
	return tmp, nil
}
func (n *Node) pull(host string, offer bool) error {
	n.mu.Lock()
	cursor := n.Through.copy()
	manual := n.manual(host)
	initial := n.Latest.Key
	initialHash := n.Latest.Hash
	n.mu.Unlock()
	var newest Record
	var remote string
	success := false
	defer func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		p := n.peers[host]
		if p != nil {
			p.connecting = false
			if success && p.ID == remote {
				p.ready = true
			}
		}
		if !n.closed && newest.At >= n.pendingAt && (newest.Hash != initialHash || newest.Resend) && newest.Key != initial && newest.Key == n.Latest.Key && newest.Key.valid() && !n.deleted(newest) && n.own().CanReceive() && n.m.Hooks.Write != nil {
			n.pending++
			n.m.Hooks.Write(newest, n.image(newest.Image))
		}
	}()
	for page := 0; page < 4096; page++ {
		doc := n.SettingsDoc()
		in := envelope{Versions: cursor, Version: doc.Version, Skip: !n.recving(), Manual: manual, Offer: offer && page == 0}
		if page == 0 {
			n.mu.Lock()
			p := n.peers[host]
			need := p == nil || !p.ready || offer
			n.mu.Unlock()
			if need {
				in.Settings = &doc
			}
		}
		out, err := n.post(host, "sync", in)
		if err != nil {
			return err
		}
		n.merge(out.Settings, out.From)
		n.observe(host, out.From, out.Platform, false, false)
		remote = out.From
		if in.Skip || out.Skip || !n.recving() {
			success = true
			return nil
		}
		progress := false
		for _, r := range out.Records {
			if err = r.validate(); err != nil {
				return err
			}
			tmp, e := n.fetch(host, r)
			if e != nil {
				return e
			}
			_, e = n.accept(r, tmp, out.From, false, false)
			if tmp != "" {
				os.Remove(tmp)
			}
			if e != nil {
				return e
			}
			if r.Seq > cursor[r.ID] {
				cursor[r.ID] = r.Seq
				progress = true
			}
			if r.Type != "tombstone" && r.newer(newest) {
				newest = r
			}
		}
		if !out.More {
			success = true
			n.mu.Lock()
			for id, seq := range out.Through {
				if id != n.id && validHex(id, 32) && seq > 0 && n.seal(id, seq) {
					n.dirty()
				}
			}
			n.mu.Unlock()
			return nil
		}
		if !progress {
			return errors.New("无效的补同步分页")
		}
	}
	return errors.New("补同步批次过多")
}
func (n *Node) batch(in envelope) (envelope, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := envelope{App: App, From: n.id, Platform: n.m.Platform, Versions: n.Versions.copy(), Through: n.Through.copy(), Skip: !n.own().CanSend() || in.Skip}
	if n.Settings.Version != in.Version {
		s := n.Settings.clone()
		out.Settings = &s
	}
	if out.Skip {
		return out, nil
	}
	// Sort small keys first. Only decode the history when this peer actually lacks a retained item.
	var keys []Key
	tombs := map[Key]Record{}
	for _, t := range n.Tombs {
		if t.Seq > in.Versions[t.ID] {
			keys = append(keys, t.Key)
			tombs[t.Key] = t
		}
	}
	for _, e := range n.Index {
		if e.Seq > in.Versions[e.ID] {
			keys = append(keys, e.Key)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.ID == b.ID {
			return a.Seq < b.Seq
		}
		return a.ID < b.ID
	})
	if len(keys) > MaxRecords {
		out.More = true
		keys = keys[:MaxRecords]
	}
	want := map[Key]Record{}
	need := false
	for _, k := range keys {
		want[k] = tombs[k]
		if want[k].Type == "" {
			need = true
		}
	}
	if need {
		err := n.scan(func(r Record) bool {
			if _, ok := want[r.Key]; ok {
				want[r.Key] = r
			}
			return true
		})
		if err != nil {
			return out, err
		}
	}
	size := 0
	for _, k := range keys {
		r := want[k]
		if r.Type == "" {
			continue
		}
		b, _ := json.Marshal(r)
		cost := len(b)
		if r.Type == "image" {
			cost += r.Size
		}
		if size+cost > MaxBatch-1<<20 && len(out.Records) > 0 {
			out.More = true
			break
		}
		size += cost
		out.Records = append(out.Records, r)
	}
	return out, nil
}
