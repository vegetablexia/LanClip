// Package core implements the transport-independent LanClip history and peer protocol.
package core

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	App        = "lanclip"
	MaxText    = 256 << 10
	MaxImage   = 16 << 20
	MaxBatch   = 24 << 20
	MaxRecords = 50
)

type Key struct {
	ID  string `json:"origin_device_id"`
	Seq int64  `json:"origin_seq"`
}
type Record struct {
	Key
	At     int64  `json:"created_at"`
	Type   string `json:"type"`
	MIME   string `json:"mime_type,omitempty"`
	Size   int    `json:"size,omitempty"`
	Hash   string `json:"hash,omitempty"`
	Text   string `json:"text,omitempty"`
	Image  string `json:"image_hash,omitempty"`
	Target *Key   `json:"target,omitempty"`
	Clear  int64  `json:"clear_before,omitempty"`
	Resend bool   `json:"resend,omitempty"`
}

func ID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func validHex(s string, n int) bool {
	if len(s) != n || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func (k Key) valid() bool { return validHex(k.ID, 32) && k.Seq > 0 }
func (r Record) newer(o Record) bool {
	if r.At != o.At {
		return r.At > o.At
	}
	if r.Seq != o.Seq {
		return r.Seq > o.Seq
	}
	return r.ID > o.ID
}
func (r Record) validate() error {
	if !r.Key.valid() || r.At <= 0 {
		return errors.New("记录来源或时间无效")
	}
	switch r.Type {
	case "text":
		if len(r.Text) > MaxText || r.Size != len(r.Text) || r.Size == 0 || !utf8.ValidString(r.Text) || strings.ContainsRune(r.Text, 0) || r.Hash != digest([]byte(r.Text)) || r.Image != "" || r.MIME != "text/plain" {
			return errors.New("文本长度、格式或摘要错误")
		}
	case "image":
		if r.MIME != "image/png" || r.Size <= 0 || r.Size > MaxImage || !validHex(r.Hash, 64) || r.Hash != r.Image || r.Text != "" {
			return errors.New("PNG 长度、格式或摘要错误")
		}
	case "tombstone":
		if r.Text != "" || r.Image != "" || r.Size != 0 || !((r.Target != nil && r.Target.valid() && r.Clear == 0) || (r.Target == nil && r.Clear > 0)) {
			return errors.New("无效的删除标记")
		}
	default:
		return errors.New("不支持的类型")
	}
	return nil
}
func preview(s string) string {
	if len(s) <= 120 {
		return s
	}
	n := 0
	for i := range s {
		if n == 120 {
			return s[:i] + "…"
		}
		n++
	}
	return s
}

type Field struct {
	Value any    `json:"value"`
	At    int64  `json:"at"`
	By    string `json:"by"`
}
type Fields map[string]Field
type Settings struct {
	Version string            `json:"version"`
	Global  Fields            `json:"global"`
	Devices map[string]Fields `json:"devices"`
}
type Patch struct {
	Global  map[string]any            `json:"global"`
	Devices map[string]map[string]any `json:"devices"`
}

func (f Fields) Bool(name string, fallback bool) bool {
	v, ok := f[name].Value.(bool)
	if ok {
		return v
	}
	return fallback
}
func (f Fields) Str(name, fallback string) string {
	v, ok := f[name].Value.(string)
	if ok {
		return v
	}
	return fallback
}
func (f Fields) Num(name string, fallback int) int {
	switch v := f[name].Value.(type) {
	case int:
		return v
	case float64:
		return int(v)
	}
	return fallback
}
func (f Fields) CanSend() bool {
	return !f.Bool("paused", false) && f.Str("direction", "both") != "receive"
}
func (f Fields) CanReceive() bool {
	return !f.Bool("paused", false) && f.Str("direction", "both") != "send"
}
func (s Settings) clone() Settings {
	var o Settings
	b, _ := json.Marshal(s)
	json.Unmarshal(b, &o)
	return o
}
func (s *Settings) rehash() {
	var keys []string
	add := func(prefix string, fs Fields) {
		for k, v := range fs {
			keys = append(keys, fmt.Sprintf("%s/%s:%d:%s\n", prefix, k, v.At, v.By))
		}
	}
	add("g", s.Global)
	for id, f := range s.Devices {
		add(id, f)
	}
	sort.Strings(keys)
	s.Version = digest([]byte(strings.Join(keys, "")))
}
func validValue(k string, v any) bool {
	if k == "" || len(k) > 96 || strings.ContainsAny(k, "\r\n:/") {
		return false
	}
	number := func(lo, hi int) bool {
		n, ok := v.(float64)
		if i, isInt := v.(int); isInt {
			n = float64(i)
			ok = true
		}
		return ok && n >= float64(lo) && n <= float64(hi) && float64(int(n)) == n
	}
	switch k {
	case "name":
		a, ok := v.(string)
		return ok && len(strings.TrimSpace(a)) > 0 && len(a) <= 160
	case "direction":
		return v == "both" || v == "send" || v == "receive"
	case "tile":
		return v == "send" || v == "open"
	case "images", "paused", "startup", "tray_notify", "buttons":
		_, ok := v.(bool)
		return ok
	case "text_limit":
		return number(1, MaxText)
	case "image_limit":
		return number(1, MaxImage)
	case "history_limit":
		return number(1, 1000)
	case "cache_limit":
		return number(1, 512<<20)
	case "web_minutes":
		return number(1, 1440)
	}
	return true
}
func (s *Settings) merge(other Settings) bool {
	changed := false
	combine := func(dst, src Fields) {
		for k, v := range src {
			old := dst[k]
			if validValue(k, v.Value) && validHex(v.By, 32) && v.At > 0 && (v.At > old.At || v.At == old.At && v.By > old.By) {
				dst[k] = v
				changed = true
			}
		}
	}
	combine(s.Global, other.Global)
	for id, fs := range other.Devices {
		if !validHex(id, 32) {
			continue
		}
		d := s.Devices[id]
		if d == nil {
			d = Fields{}
		}
		combine(d, fs)
		if len(d) > 0 {
			s.Devices[id] = d
		}
	}
	if changed {
		s.rehash()
	}
	return changed
}
func (s *Settings) patch(p Patch, id string) (bool, error) {
	other := Settings{Global: Fields{}, Devices: map[string]Fields{}}
	fill := func(dst, old Fields, values map[string]any) error {
		for k, v := range values {
			if !validValue(k, v) {
				return fmt.Errorf("设置值无效 %s", k)
			}
			dst[k] = Field{v, max(time.Now().UnixMilli(), old[k].At+1), id}
		}
		return nil
	}
	if err := fill(other.Global, s.Global, p.Global); err != nil {
		return false, err
	}
	for device, vs := range p.Devices {
		if !validHex(device, 32) {
			return false, errors.New("设备 ID 无效")
		}
		fs := Fields{}
		if err := fill(fs, s.Devices[device], vs); err != nil {
			return false, err
		}
		other.Devices[device] = fs
	}
	return s.merge(other), nil
}

type Vector map[string]int64

func (v Vector) copy() Vector {
	r := Vector{}
	for id, n := range v {
		r[id] = n
	}
	return r
}
func (v Vector) summary() string {
	var keys []string
	for id, n := range v {
		if n > 0 {
			keys = append(keys, fmt.Sprintf("%s:%d\n", id, n))
		}
	}
	sort.Strings(keys)
	return digest([]byte(strings.Join(keys, "")))[:16]
}
