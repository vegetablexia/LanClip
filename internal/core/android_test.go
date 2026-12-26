package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"
)

// Only run against a disposable Android instance with WebUI enabled, grouped on
// LANCLIP_ANDROID_PORT, and adb forward tcp:49175 tcp:<group-port>.
// This test deliberately modifies settings and clears test history.
func TestAndroidInteroperability(t *testing.T) {
	port, err := strconv.Atoi(os.Getenv("LANCLIP_ANDROID_PORT"))
	if err != nil {
		t.Skip("requires disposable Android emulator")
	}
	const endpoint = "127.0.0.1:49175"
	base := "http://" + endpoint + "/api/"
	var phone Status
	if err = json.Unmarshal(request(t, base+"status", "", 200), &phone); err != nil || phone.Port != port || phone.Platform != "android" {
		t.Fatal(phone, err)
	}
	a, c := fixture(t, "127.0.0.1", port)
	n := a.Node()
	// qemu and ADB NAT hide the guest address. Redirect just this test's outbound
	// transport. The guest reaches this Go node at its normal gateway 10.0.2.2.
	n.client.Transport = &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: time.Second * 4}).DialContext(ctx, "tcp4", endpoint)
	}}
	t.Cleanup(func() {
		if t.Failed() {
			t.Log("go status", n.Status(), "peers", n.Peers(), "last", c.last(), "log", n.log.Read())
			list, _, _ := n.History(0)
			t.Log("go history count", len(list))
		}
	})
	request(t, base+"resume", "{}", 200)
	request(t, base+"peers", `{"host":"10.0.2.2"}`, 200)
	eventually(t, func() bool {
		if !ready(n, 1) {
			return false
		}
		var ps []struct {
			ID, Host      string
			Ready, Online bool
		}
		json.Unmarshal(request(t, base+"peers", "", 200), &ps)
		for _, p := range ps {
			if p.ID == a.ID && p.Host == "10.0.2.2" && p.Ready && p.Online {
				return true
			}
		}
		return false
	})
	info := func() Status {
		var s Status
		if e := json.Unmarshal(request(t, base+"status", "", 200), &s); e != nil {
			t.Fatal(e)
		}
		return s
	}
	prefix := strconv.FormatInt(time.Now().UnixMilli(), 10)
	msg := "Windows → Android 🌏 " + prefix
	begin := time.Now()
	n.Copied(msg, nil)
	eventually(t, func() bool { return info().Current.Hash == digest([]byte(msg)) })
	t.Logf("Go → Android with debounce and polling %s", time.Since(begin))
	reverse := "Android → Windows " + prefix
	t.Log("android send", string(request(t, base+"send", `{"type":"text","text":"`+reverse+`"}`, 200)))
	eventually(t, func() bool { return c.last().Text == reverse })
	checkDuplicate := func(path, mime string, body []byte) {
		t.Helper()
		before := info().Current.Key
		resp, err := http.Post(base+path, mime, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var duplicate struct {
			Duplicate bool
			Sent      int
		}
		err = json.NewDecoder(resp.Body).Decode(&duplicate)
		if err != nil || resp.StatusCode != 200 || !duplicate.Duplicate || duplicate.Sent != 0 || info().Current.Key != before {
			t.Fatalf("%s duplicate result %+v, HTTP %d, %v", path, duplicate, resp.StatusCode, err)
		}
	}
	payload, _ := json.Marshal(map[string]string{"type": "text", "text": reverse})
	checkDuplicate("send", "application/json", payload)
	// A lost ACK can cause the same peer record to arrive a second time.
	n.mu.Lock()
	first, err := n.find(Key{a.ID, 1})
	n.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := n.send("127.0.0.1", first); err != nil || info().Current.Key != c.last().Key {
		t.Fatal("retransmitted peer record", err)
	}
	before := info()
	var duplicate struct {
		Sent int `json:"sent"`
	}
	if err := json.Unmarshal(request(t, base+"send", `{"type":"text","text":"`+reverse+`"}`, 200), &duplicate); err != nil || duplicate.Sent != 0 || info().Current.Key != before.Current.Key {
		t.Fatal("Android duplicate send changed the current record", err)
	}
	img := testPNG()
	if _, e := n.Image(bytes.NewReader(img)); e != nil {
		t.Fatal(e)
	}
	eventually(t, func() bool { return info().Current.Image == digest(img) })
	if !bytes.Equal(request(t, base+"history/image/"+digest(img), "", 200), img) {
		t.Fatal("PNG corrupted")
	}
	alt := testPNGColor(195)
	resp, e := http.Post(base+"send-image", "image/png", bytes.NewReader(alt))
	if e != nil {
		t.Fatal(e)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, string(b))
	}
	eventually(t, func() bool { return c.last().Image == digest(alt) && n.has(digest(alt)) })
	checkDuplicate("send-image", "image/png", alt)
	t.Log("duplicate text, PNG and peer replay acknowledged without a new key")
	before = info()
	resp, e = http.Post(base+"send-image", "image/png", bytes.NewReader(alt))
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || info().Current.Key != before.Current.Key {
		t.Fatal("Android duplicate PNG send", resp.Status)
	}
	if err = n.Patch(Patch{Devices: map[string]map[string]any{phone.ID: {"name": "Test Android", "buttons": false, "paused": true}}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return info().Paused && info().Name == "Test Android" })
	n.Text("offline " + prefix)
	request(t, base+"resume", "{}", 200)
	eventually(t, func() bool { return info().Current.Hash == digest([]byte("offline "+prefix)) })
	request(t, base+"settings", `{"devices":{"`+a.ID+`":{"startup":false,"name":"Desk","future":"kept"}}}`, 200)
	eventually(t, func() bool {
		return !a.Status().Startup && a.Status().Name == "Desk" && n.SettingsDoc().Devices[a.ID].Str("future", "") == "kept"
	})
	eventually(t, func() bool {
		return n.SettingsDoc().Version == func() string {
			var doc Settings
			json.Unmarshal(request(t, base+"settings", "", 200), &doc)
			return doc.Version
		}()
	})
	request(t, base+"clear", "{}", 200)
	eventually(t, func() bool { return len(history(t, n)) == 0 && !n.has(digest(alt)) })
	last := info().Current
	if last.Hash != digest([]byte("offline "+prefix)) {
		t.Fatal("unexpected current after clear", last)
	}
	payload, _ = json.Marshal(map[string]string{"type": "text", "text": "offline " + prefix})
	request(t, base+"send", string(payload), 200)
	eventually(t, func() bool { return len(history(t, n)) == 1 && info().Current.Key != last.Key })
	request(t, base+"clear", "{}", 200)
	eventually(t, func() bool { return len(history(t, n)) == 0 })
	t.Log("text, binary PNG, settings digest, remote pause, catch-up, tombstone OK")
}
