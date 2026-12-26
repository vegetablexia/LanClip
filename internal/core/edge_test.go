package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestIdentityRetentionResend(t *testing.T) {
	a, p := start(t)
	b, c := fixture(t, "127.1.1.7", p)
	n := a.Node()
	n.Add(b.Bind)
	eventually(t, func() bool { return ready(n, 1) && ready(b.Node(), 1) })
	n.Text("再发")
	eventually(t, func() bool { return c.last().Text == "再发" })
	old := c.last().Key
	if _, err := n.Resend(old); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return c.last().Seq > old.Seq })
	if len(history(t, b.Node())) != 2 {
		t.Fatal("resend lost")
	}
	n.Local("direction", "receive")
	if _, e := n.Text("blocked"); e == nil {
		t.Fatal("direction")
	}
	n.Local("direction", "both")
	f := n.SettingsDoc()
	unchanged := f.Version
	if err := n.Patch(Patch{Global: map[string]any{"images": false, "history_limit": -1}}); err == nil || n.SettingsDoc().Version != unchanged {
		t.Fatal("invalid patch modified state")
	}
	// Force two concurrent edits at equal timestamp. Order must not affect convergence.
	older := Field{Value: "A", At: time.Now().UnixMilli() + 2000, By: strings.Repeat("a", 32)}
	newer := older
	newer.By = strings.Repeat("b", 32)
	newer.Value = "B"
	doc := func(field Field) Settings { return Settings{Devices: map[string]Fields{a.ID: {"name": field}}} }
	other := f.clone()
	f.merge(doc(older))
	f.merge(doc(newer))
	other.merge(doc(newer))
	other.merge(doc(older))
	if f.Version != other.Version || f.Devices[a.ID].Str("name", "") != "B" {
		t.Fatal("conflict resolution")
	}
}

func TestAdminPNGAndPoll(t *testing.T) {
	a, _ := start(t)
	n := a.Node()
	u := a.WebURL()
	n.mu.Lock()
	expiry := n.webUntil
	n.mu.Unlock()
	req, _ := http.NewRequest("GET", u+"api/status", nil)
	req.Header.Set("X-Lanclip-Poll", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	n.mu.Lock()
	ttl := n.webUntil
	n.mu.Unlock()
	if !ttl.Equal(expiry) {
		t.Fatal("poll extended web session")
	}
	send := func(data []byte) {
		res, err := http.Post(u+"api/send-image", "image/png", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatal(res.Status)
		}
	}
	one, two := testPNG(), testPNGColor(127)
	data, _ := json.Marshal(Patch{Global: map[string]any{"cache_limit": max(len(one), len(two))}})
	request(t, u+"api/settings", string(data), 200)
	send(one)
	if !bytes.Equal(request(t, u+"api/history/image/"+digest(one), "", 200), one) {
		t.Fatal("image bytes")
	}
	send(two)
	if len(history(t, n)) != 1 || n.has(digest(one)) {
		t.Fatal("cache limit")
	}
	request(t, u+"api/clear", "{}", 200)
	if len(history(t, n)) != 0 || n.has(digest(two)) {
		t.Fatal("cache on clear")
	}
	request(t, u+"api/pause", "{}", 200)
	request(t, u+"peer/push", fmt.Sprintf(`{"from":"%s","app":"lanclip"}`, ID()), 409)
	request(t, u+"api/resume", "{}", 200)
}
func TestColdJoinDoesNotReceiveDeletedHistory(t *testing.T) {
	a, p := start(t)
	n := a.Node()
	n.Text("gone")
	victim := n.Status().Current.Key
	n.Text("kept")
	if err := n.Remove(&victim); err != nil {
		t.Fatal(err)
	}
	b, c := fixture(t, "127.1.1.9", p)
	b.Node().Add(a.Bind)
	eventually(t, func() bool { return c.last().Text == "kept" })
	items := history(t, b.Node())
	if len(items) != 1 || items[0].Text != "kept" {
		t.Fatal(items)
	}
}

func TestCopySameContentAfterDeletion(t *testing.T) {
	m, _ := start(t)
	n := m.Node()
	for _, clearAll := range []bool{false, true} {
		if _, err := n.Text("reusable"); err != nil {
			t.Fatal(err)
		}
		old := n.Status().Current.Key
		target := &old
		if clearAll {
			target = nil
		}
		if err := n.Remove(target); err != nil {
			t.Fatal(err)
		}
		if len(history(t, n)) != 0 {
			t.Fatal("not removed")
		}
		for i := 0; i < 2; i++ {
			if _, err := n.Text("reusable"); err != nil {
				t.Fatal(err)
			}
		}
		items := history(t, n)
		if len(items) != 1 || items[0].Seq <= old.Seq || items[0].Text != "reusable" {
			t.Fatalf("clear=%t, history=%+v", clearAll, items)
		}
	}
}

func TestImmediateReopen(t *testing.T) {
	m, port := start(t)
	id := m.ID
	for i := 0; i < 12; i++ {
		m.Close()
		next, err := Open(m.Options)
		if err != nil {
			t.Fatal(err)
		}
		m = next
		s := m.Status()
		if s.Setup || s.Port != port || s.ID != id {
			m.Close()
			t.Fatalf("reopen %d: %+v", i, s)
		}
	}
	m.Close()
}
