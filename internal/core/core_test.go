package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

type capture struct {
	sync.Mutex
	items []Record
}

func (c *capture) write(r Record, _ string) { c.Lock(); defer c.Unlock(); c.items = append(c.items, r) }
func (c *capture) last() Record {
	c.Lock()
	defer c.Unlock()
	if len(c.items) == 0 {
		return Record{}
	}
	return c.items[len(c.items)-1]
}
func fixture(t *testing.T, host string, port int) (*Manager, *capture) {
	t.Helper()
	c := &capture{}
	m, err := Open(Options{Dir: t.TempDir(), Name: host, Bind: host, Web: fstest.MapFS{"index.html": {Data: []byte("LanClip")}}, Hooks: Hooks{Write: c.write}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	if port != 0 {
		if err = m.Configure(port); err != nil {
			t.Fatal(err)
		}
	}
	return m, c
}
func start(t *testing.T) (*Manager, int) {
	t.Helper()
	m, _ := fixture(t, "127.1.1.1", 0)
	p, err := m.RandomPort()
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Configure(p); err != nil {
		t.Fatal(err)
	}
	return m, p
}
func eventually(t *testing.T, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition timed out")
}
func testPNG() []byte { return testPNGColor(31) }
func testPNGColor(red byte) []byte {
	var buf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 12, 9))
	img.Set(1, 3, color.NRGBA{red, 255, 45, 90})
	png.Encode(&buf, img)
	return buf.Bytes()
}
func history(t *testing.T, n *Node) []Record {
	t.Helper()
	list, _, err := n.History(0)
	if err != nil {
		t.Fatal(err)
	}
	return list
}
func request(t *testing.T, url, body string, code int) []byte {
	t.Helper()
	var r *http.Response
	var err error
	if body != "" {
		r, err = http.Post(url, "application/json", strings.NewReader(body))
	} else {
		r, err = http.Get(url)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil || r.StatusCode != code {
		t.Fatalf("%s: %d, %s, %v", url, r.StatusCode, b, err)
	}
	return b
}
func TestSetupWebGateConflict(t *testing.T) {
	a, _ := fixture(t, "127.1.1.1", 0)
	setup := a.WebURL()
	request(t, setup, "", 200)
	request(t, setup+"api/history", "", 404)
	request(t, setup+"api/setup", `{"mode":"join","port":80}`, 400)
	p, _ := a.RandomPort()
	cfg := fmt.Sprintf(`{"mode":"create","port":%d}`, p)
	addr := fmt.Sprintf("127.1.1.1:%d", p)
	udp, err := net.ListenPacket("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	request(t, setup+"api/setup", cfg, 400)
	udp.Close()
	tcp, err := net.Listen("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	request(t, setup+"api/setup", cfg, 400)
	tcp.Close()
	request(t, setup+"api/setup", cfg, 200)
	url := "http://" + addr + "/"
	request(t, url, "", 404)
	request(t, url+"api/status", "", 404)
	request(t, url+"peer/sync", `{"app":"other"}`, 400)
	a.WebURL()
	request(t, url+"api/status", "", 200)
	request(t, url+"api/send", `{"type":"text","text":"hello"}`, 200)
	request(t, url+"api/webui/close", "{}", 200)
	request(t, url+"api/status", "", 404)
	a.WebURL()
	n := a.Node()
	n.mu.Lock()
	ttl := time.Until(n.webUntil)
	n.webUntil = time.Now().Add(-time.Second)
	n.mu.Unlock()
	if ttl < 599*time.Second || ttl > 600*time.Second {
		t.Fatal(ttl)
	}
	request(t, url, "", 404)
	a.Close()
	b, e := Open(a.Options)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	if b.ID != a.ID || b.Status().Port != p || b.Status().Setup || b.Status().Web || len(history(t, b.Node())) != 1 {
		t.Fatal(b.Status())
	}
	other := a.Options
	other.Dir = t.TempDir()
	putJSON(filepath.Join(other.Dir, "config.json"), config{ID(), p})
	conflict, e := Open(other)
	if e != nil {
		t.Fatal(e)
	}
	defer conflict.Close()
	if conflict.Status().Port != p || conflict.Status().Conflict == "" || !conflict.Status().Setup {
		t.Fatal(conflict.Status())
	}
	otherPort, _ := b.RandomPort()
	request(t, b.WebURL()+"api/port", fmt.Sprintf(`{"port":%d}`, otherPort), 200)
	if b.Status().Web || len(history(t, b.Node())) != 0 {
		t.Fatal("new group leaks data")
	}
}
func ready(n *Node, count int) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	i := 0
	for _, p := range n.peers {
		if p.ready && p.Online {
			i++
		}
	}
	return i >= count
}
func TestThreePeers(t *testing.T) {
	a, p := start(t)
	b, bc := fixture(t, "127.1.1.2", p)
	c, cc := fixture(t, "127.1.1.3", p)
	// Simulate one discovery datagram. Subsequent connections use real HTTP and UDP.
	a.Node().udp.WriteToUDP(a.Node().announcement(), &net.UDPAddr{IP: net.ParseIP(b.Bind), Port: p})
	if err := c.Node().Add(b.Bind); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return ready(a.Node(), 1) && ready(b.Node(), 2) && ready(c.Node(), 1) })
	begin := time.Now()
	a.Node().Copied("drop", nil)
	a.Node().Copied("你好 🌲", nil)
	eventually(t, func() bool { return bc.last().Text == "你好 🌲" && cc.last().Text == "你好 🌲" })
	t.Log("two hops including debounce", time.Since(begin))
	bcText := bc.last().Text
	b.Node().Copied(bcText, nil)
	time.Sleep(200 * time.Millisecond)
	for _, m := range []*Manager{a, b, c} {
		if len(history(t, m.Node())) != 1 {
			t.Fatal("duplicate", history(t, m.Node()))
		}
	}
	pic := testPNG()
	if _, e := c.Node().Image(bytes.NewReader(pic)); e != nil {
		t.Fatal(e)
	}
	eventually(t, func() bool { return a.Status().Current.Hash == digest(pic) && bc.last().Type == "image" })
	if v, e := os.ReadFile(a.Node().image(digest(pic))); e != nil || !bytes.Equal(v, pic) {
		t.Fatal(e)
	}
	if err := a.Node().Patch(Patch{Devices: map[string]map[string]any{b.ID: {"paused": true, "name": "office", "future_field": "keep", "buttons": false}}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool {
		return b.Status().Paused && c.Node().SettingsDoc().Devices[b.ID].Str("future_field", "") == "keep"
	})
	a.Node().Text("在暂停时复制")
	if _, err := b.Node().Text("forbidden"); err == nil {
		t.Fatal("paused accepted")
	}
	if e := a.Node().Patch(Patch{Devices: map[string]map[string]any{b.ID: {"paused": false}}}); e != nil {
		t.Fatal(e)
	}
	eventually(t, func() bool { return !b.Status().Paused && bc.last().Text == "在暂停时复制" })
	c.Close()
	if err := a.Node().Remove(nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return len(history(t, b.Node())) == 0 })
	if a.Node().has(digest(pic)) || b.Node().has(digest(pic)) {
		t.Fatal("image retained")
	}
	a.Node().Text("after clear")
	eventually(t, func() bool { return bc.last().Text == "after clear" })
	c2, err := Open(c.Options)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	eventually(t, func() bool { return cc.last().Text == "after clear" && len(history(t, c2.Node())) == 1 })
	e := history(t, c2.Node())[0]
	if err = c2.Node().Remove(&e.Key); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return len(history(t, b.Node())) == 0 })
	b.Node().Refresh()
	a.Node().Refresh()
	eventually(t, func() bool { return len(history(t, a.Node())) == 0 })
}
func TestOutOfOrderRetentionCorruption(t *testing.T) {
	m, _ := start(t)
	n := m.Node()
	id := ID()
	newRec := func(seq int64) Record {
		text := fmt.Sprint(seq)
		return Record{Key: Key{id, seq}, At: seq, Text: text, Size: len(text), Hash: digest([]byte(text)), Type: "text", MIME: "text/plain"}
	}
	for _, seq := range []int64{3, 1, 1, 2} {
		if _, err := n.accept(newRec(seq), "", id, false, true); err != nil {
			t.Fatal(err)
		}
	}
	if len(history(t, n)) != 3 || m.Status().Current.Seq != 3 || n.Through[id] != 3 {
		t.Fatal("gap or LWW error")
	}
	k := Key{id, 4}
	tomb := Record{Key: Key{id, 5}, Type: "tombstone", At: 5, Target: &k}
	n.accept(tomb, "", id, false, true)
	n.accept(newRec(4), "", id, false, true)
	if len(history(t, n)) != 3 {
		t.Fatal("resurrection")
	}
	n.Patch(Patch{Global: map[string]any{"history_limit": 2}})
	n.Text("last")
	if len(history(t, n)) != 2 {
		t.Fatal("retention")
	}
	if _, err := n.Text(strings.Repeat("x", MaxText+1)); err == nil {
		t.Fatal("large text")
	}
	if _, err := n.Image(io.LimitReader(zeros{}, MaxImage+1)); err == nil {
		t.Fatal("large image")
	}
	m.Close()
	f, _ := os.OpenFile(n.file("history.jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	f.WriteString("{broken")
	f.Close()
	restored, err := Open(m.Options)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if restored.Log.Read() != "" {
		t.Fatal("read history on startup")
	}
	if len(history(t, restored.Node())) != 2 || !strings.Contains(restored.Log.Read(), "损坏") {
		t.Fatal("corrupt line handling")
	}
	old := restored.Status().Current.Seq
	restored.Node().Text("recovered")
	if restored.Status().Current.Seq <= old || len(history(t, restored.Node())) != 2 {
		t.Fatal("restart")
	}
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

func TestPagedCatchUp(t *testing.T) {
	a, p := start(t)
	b, bc := fixture(t, "127.1.1.4", p)
	a.Node().Patch(Patch{Global: map[string]any{"history_limit": 107, "images": false}})
	for i := 1; i <= 107; i++ {
		if _, e := a.Node().Text(fmt.Sprint(i)); e != nil {
			t.Fatal(e)
		}
	}
	out, e := a.Node().batch(envelope{})
	if e != nil || !out.More || len(out.Records) != 50 {
		t.Fatal(e, len(out.Records))
	}
	b.Node().Add(a.Bind)
	eventually(t, func() bool { _, total, _ := b.Node().History(0); return total == 107 && bc.last().Text == "107" })
	if b.Node().SettingsDoc().Global.Bool("images", true) {
		t.Fatal("group settings")
	}
	if _, err := b.Node().Image(bytes.NewReader(testPNG())); err == nil {
		t.Fatal("image disabled")
	}
	b.Node().Local("direction", "receive")
	if _, err := b.Node().Text("not allowed"); err == nil {
		t.Fatal("bad direction")
	}
	if len(history(t, b.Node())) != 20 {
		t.Fatal("bad page")
	}
	page, total, _ := b.Node().History(5)
	if len(page) != 7 || total != 107 {
		t.Fatal("bad last page")
	}
}
func TestDifferentPortsAndLabels(t *testing.T) {
	a, p := start(t)
	if p == 49151 {
		p -= 2
	}
	b, _ := fixture(t, "127.1.1.2", p+1)
	dst := &net.UDPAddr{IP: net.ParseIP(b.Bind), Port: p + 1}
	a.Node().udp.WriteToUDP(a.Node().announcement(), dst)
	b.Node().udp.WriteToUDP([]byte(`{"app":"other"}`), dst)
	time.Sleep(time.Millisecond * 100)
	if len(b.Node().Peers()) > 0 {
		t.Fatal("discovery mixed groups")
	}
	raw, _ := json.Marshal(map[string]any{"app": "other", "from": a.ID, "records": []int{}})
	request(t, fmt.Sprintf("http://%s:%d/peer/push", b.Bind, p+1), string(raw), 400)
}
