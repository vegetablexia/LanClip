package core

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

func putJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err = os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
func getJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

type Log struct {
	mu      sync.Mutex
	path    string
	pending []byte
	timer   *time.Timer
	warn    func(string)
}

func NewLog(dir string) *Log { return &Log{path: filepath.Join(dir, "lanclip.log")} }
func (l *Log) Path() string  { return l.path }
func (l *Log) Warn(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	l.mu.Lock()
	l.pending = append(l.pending, time.Now().Format("2006-01-02 15:04:05 ")+msg+"\n"...)
	if l.timer == nil {
		l.timer = time.AfterFunc(time.Second, l.Flush)
	}
	fn := l.warn
	l.mu.Unlock()
	if fn != nil {
		fn(msg)
	}
}
func (l *Log) Flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	if len(l.pending) == 0 {
		return
	}
	if st, err := os.Stat(l.path); err == nil && st.Size()+int64(len(l.pending)) > 256<<10 {
		os.Rename(l.path, l.path+".1")
	}
	if f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
		if len(l.pending) > 256<<10 {
			l.pending = l.pending[len(l.pending)-(256<<10):]
		}
		f.Write(l.pending)
		f.Close()
	}
	l.pending = nil
}
func (l *Log) Read() string {
	l.Flush()
	b, _ := os.ReadFile(l.path)
	if len(b) > 32000 {
		b = b[len(b)-32000:]
	}
	return string(b)
}

// Stage one bounded binary stream on the same volume as the final file.
func stageImage(dir string, src io.Reader, limit int) (string, Record, error) {
	f, err := os.CreateTemp(dir, ".incoming-")
	if err != nil {
		return "", Record{}, err
	}
	path := f.Name()
	ok := false
	defer func() {
		f.Close()
		if !ok {
			os.Remove(path)
		}
	}()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(src, int64(limit)+1))
	if err != nil {
		return "", Record{}, err
	}
	if n > int64(limit) {
		return "", Record{}, fmt.Errorf("图片超过限制 %d 字节", limit)
	}
	if _, err = f.Seek(0, 0); err != nil {
		return "", Record{}, err
	}
	cfg, err := png.DecodeConfig(f)
	if err != nil || int64(cfg.Width)*int64(cfg.Height) > 32<<20 {
		return "", Record{}, errors.New("PNG 无效或像素过多")
	}
	hash := hex.EncodeToString(h.Sum(nil))
	ok = true
	return path, Record{Type: "image", Size: int(n), Hash: hash, Image: hash, MIME: "image/png"}, nil
}

type ref struct {
	Key
	At    int64  `json:"at"`
	Image string `json:"image,omitempty"`
	Bytes int    `json:"bytes,omitempty"`
}
type state struct {
	Versions Vector            `json:"versions"`
	Through  Vector            `json:"through"`
	Extra    map[string]Vector `json:"extra"`
	Reserved int64             `json:"reserved"`
	Latest   Record            `json:"latest"`
	Settings Settings          `json:"settings"`
	Manual   []string          `json:"manual"`
	Index    []ref             `json:"index"`
	Tombs    []Record          `json:"tombstones"`
	Dead     int               `json:"dead"`
}
type store struct {
	state
	dir, id string
	log     *Log
	next    int64
}

func loadStore(dir, id, name, platform string, log *Log) (*store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "images"), 0700); err != nil {
		return nil, err
	}
	d := &store{dir: dir, id: id, log: log}
	d.Versions = Vector{}
	d.Through = Vector{}
	d.Extra = map[string]Vector{}
	d.Settings = Settings{Global: Fields{}, Devices: map[string]Fields{}}
	err := getJSON(d.file("state.json"), &d.state)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("状态文件损坏 %w", err)
	}
	if d.Versions == nil || d.Through == nil || d.Extra == nil || d.Settings.Devices == nil || d.Settings.Global == nil {
		return nil, errors.New("状态文件不完整")
	}
	d.next = max(d.Reserved, d.Versions[id])
	if d.Settings.Devices[id] == nil {
		_, err = d.Settings.patch(Patch{Devices: map[string]map[string]any{id: {"name": name, "platform": platform, "startup": platform == "windows"}}}, id)
		if err != nil {
			return nil, err
		}
		if err = d.save(); err != nil {
			return nil, err
		}
	}
	return d, nil
}
func (d *store) file(s string) string { return filepath.Join(d.dir, s) }
func (d *store) save() error          { return putJSON(d.file("state.json"), d.state) }
func (d *store) image(hash string) string {
	if !validHex(hash, 64) {
		return ""
	}
	return d.file("images/" + hash + ".png")
}
func (d *store) has(hash string) bool {
	fi, e := os.Stat(d.image(hash))
	return e == nil && fi.Size() > 0
}
func (d *store) own() Fields { return d.Settings.Devices[d.id] }
func (d *store) assign(r *Record) error {
	// Reserve ahead of publishing so an abrupt exit cannot reuse a sequence.
	if d.next >= d.Reserved {
		d.Reserved = d.next + 256
		if err := d.save(); err != nil {
			d.Reserved = d.next
			return err
		}
	}
	d.next++
	r.Key = Key{d.id, d.next}
	r.At = max(time.Now().UnixMilli(), d.Latest.At+1)
	for _, t := range d.Tombs {
		r.At = max(r.At, t.Clear+1)
	}
	return nil
}
func (d *store) seen(k Key) bool {
	return k.Seq <= d.Through[k.ID] || d.Extra[k.ID][fmt.Sprint(k.Seq)] != 0
}
func (d *store) seal(id string, n int64) bool {
	if n <= d.Through[id] {
		return false
	}
	extra := d.Extra[id]
	for k, s := range extra {
		if s <= n {
			delete(extra, k)
		}
	}
	for extra[fmt.Sprint(n+1)] > 0 {
		n++
		delete(extra, fmt.Sprint(n))
	}
	if len(extra) == 0 {
		delete(d.Extra, id)
	}
	d.Through[id] = n
	d.Versions[id] = max(d.Versions[id], n)
	return true
}
func (d *store) mark(k Key) {
	if k.ID == d.id || k.Seq == d.Through[k.ID]+1 {
		d.seal(k.ID, k.Seq)
		return
	}
	d.Versions[k.ID] = max(k.Seq, d.Versions[k.ID])
	if d.Extra[k.ID] == nil {
		d.Extra[k.ID] = Vector{}
	}
	d.Extra[k.ID][fmt.Sprint(k.Seq)] = k.Seq
}
func (t Record) removes(k Key, at int64) bool {
	return (t.Target != nil && *t.Target == k) || (t.Clear > 0 && at <= t.Clear)
}
func (d *store) deleted(r Record) bool {
	for _, t := range d.Tombs {
		if t.removes(r.Key, r.At) {
			return true
		}
	}
	return false
}
func (d *store) tomb(t Record) {
	// A later clear supersedes earlier clears. Targeted markers may refer to future clocks.
	if t.Clear > 0 {
		kept := d.Tombs[:0]
		for _, old := range d.Tombs {
			if old.Clear > t.Clear {
				return
			}
			if old.Clear == 0 {
				kept = append(kept, old)
			}
		}
		d.Tombs = kept
	}
	d.Tombs = append(d.Tombs, t)
}
func (d *store) appendLine(r Record) error {
	f, err := os.OpenFile(d.file("history.jsonl"), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.Size() == 0 {
		if _, err = f.WriteString("{\"format\":1}\n"); err != nil {
			return err
		}
	} else {
		var last [1]byte
		if _, err = f.ReadAt(last[:], fi.Size()-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			if _, err = f.WriteString("\n"); err != nil {
				return err
			}
		}
	}
	if err = json.NewEncoder(f).Encode(r); err != nil {
		return err
	}
	entry := ref{Key: r.Key, At: r.At, Image: r.Image}
	if r.Image != "" {
		entry.Bytes = r.Size
	}
	i := len(d.Index)
	for i > 0 && d.Index[i-1].At > r.At {
		i--
	}
	d.Index = append(d.Index, ref{})
	copy(d.Index[i+1:], d.Index[i:])
	d.Index[i] = entry
	return nil
}
func (d *store) trim(t *Record) {
	counts := map[string]int{}
	bytes := 0
	for _, v := range d.Index {
		if v.Image != "" {
			if counts[v.Image] == 0 {
				bytes += v.Bytes
			}
			counts[v.Image]++
		}
	}
	drop := func(v ref) {
		d.Dead++
		if v.Image != "" {
			counts[v.Image]--
			if counts[v.Image] == 0 {
				bytes -= v.Bytes
				os.Remove(d.image(v.Image))
			}
		}
	}
	if t != nil {
		kept := d.Index[:0]
		for _, v := range d.Index {
			if t.removes(v.Key, v.At) {
				drop(v)
			} else {
				kept = append(kept, v)
			}
		}
		d.Index = kept
	}
	g := d.Settings.Global
	for len(d.Index) > g.Num("history_limit", 50) || bytes > g.Num("cache_limit", 32<<20) {
		drop(d.Index[0])
		d.Index = d.Index[1:]
	}
}
func (d *store) scan(visit func(Record) bool) error {
	f, err := os.Open(d.file("history.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	live := map[Key]bool{}
	for _, v := range d.Index {
		live[v.Key] = true
	}
	scan := bufio.NewReaderSize(f, 65536)
	var line []byte
	for i := 1; ; i++ {
		part, more, err := scan.ReadLine()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		line = append(line[:0], part...)
		for more {
			part, more, err = scan.ReadLine()
			if err != nil {
				return err
			}
			if len(line) < 2<<20 {
				line = append(line, part...)
			}
		}
		if i == 1 && string(line) == "{\"format\":1}" {
			continue
		}
		var r Record
		if len(line) > 2<<20 || json.Unmarshal(line, &r) != nil || r.validate() != nil {
			d.log.Warn("历史第 %d 行损坏，已跳过", i)
			continue
		}
		if live[r.Key] {
			delete(live, r.Key)
			if !visit(r) {
				break
			}
		}
	}
	return nil
}
func (d *store) find(k Key) (Record, error) {
	var result Record
	err := d.scan(func(r Record) bool {
		if r.Key == k {
			result = r
			return false
		}
		return true
	})
	if err == nil && result.Type == "" {
		err = errors.New("历史记录不存在")
	}
	return result, err
}
func (d *store) compact() error {
	path := d.file("history.jsonl")
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	w.WriteString("{\"format\":1}\n")
	enc := json.NewEncoder(w)
	var writeErr error
	scanErr := d.scan(func(r Record) bool { writeErr = enc.Encode(r); return writeErr == nil })
	err = errors.Join(scanErr, writeErr, w.Flush(), f.Sync(), f.Close())
	if err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err == nil {
		d.Dead = 0
	}
	return err
}
