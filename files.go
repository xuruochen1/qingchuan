package main

import (
	"archive/zip"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/skip2/go-qrcode"
)

func (r *room) qr(w http.ResponseWriter, q *http.Request, d *device) {
	r.Lock()
	link := "http://" + r.addr + "/#join=" + r.pin
	r.Unlock()
	png, err := qrcode.Encode(link, qrcode.Medium, 320)
	if err != nil {
		fail(w, 500, "二维码生成失败")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(png)
}
func filename(name string) string {
	name = strings.Map(func(c rune) rune {
		if strings.ContainsRune("\\/:*?\"<>|", c) || unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			return '_'
		}
		return c
	}, name)
	name = strings.Trim(name, " .")
	if name == "" {
		return "未命名文件"
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".lnk", ".url", ".scf", ".library-ms", ".search-ms", ".settingcontent-ms", ".webloc":
		name += ".download"
	}
	if !filepath.IsLocal(name) || strings.EqualFold(name, "desktop.ini") || strings.EqualFold(name, "autorun.inf") {
		name = "_" + name
	}
	ext := filepath.Ext(name)
	if len(ext) > 32 {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	for len(stem) > 180 {
		_, n := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-n]
	}
	return stem + ext
}
func numbered(name string, i int) string {
	if i == 0 {
		return name
	}
	ext := filepath.Ext(name)
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
}
func (r *room) upload(w http.ResponseWriter, q *http.Request, d *device) {
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	default:
		fail(w, 429, "传输繁忙，请稍后重试")
		return
	}
	name, err := url.PathUnescape(q.Header.Get("X-File-Name"))
	if err != nil || name == "" || !utf8.ValidString(name) || q.ContentLength < 0 {
		fail(w, 400, "无法读取文件信息")
		return
	}
	name = filename(name)
	dir := r.temp
	if !d.Owner {
		dir = r.folder
	}
	r.Lock()
	epoch := r.pin
	r.Unlock()
	f, err := os.CreateTemp(dir, ".qingchuan-*.part")
	if err != nil {
		fail(w, 507, "无法写入接收目录")
		return
	}
	partial := f.Name()
	keep := false
	defer func() {
		if !keep {
			os.Remove(partial)
		}
	}()
	n, err := io.Copy(f, q.Body)
	closeErr := f.Close()
	if err != nil || closeErr != nil || n != q.ContentLength {
		fail(w, 507, "传输中断或磁盘空间不足")
		return
	}
	saved := partial
	info, err := os.Stat(partial)
	if err != nil {
		fail(w, 500, "暂存文件丢失")
		return
	}
	r.Lock()
	defer r.Unlock()
	if r.members[r.key(q)] != d || epoch != r.pin {
		fail(w, 409, "房间已更新，请重新选择文件")
		return
	}
	if !d.Owner {
		for i := 0; ; i++ {
			dest := filepath.Join(dir, numbered(name, i))
			err = os.Link(partial, dest)
			if os.IsExist(err) {
				continue
			}
			if err != nil {
				fail(w, 507, "无法保存文件，请检查接收目录及磁盘格式")
				return
			}
			saved = dest
			name = filepath.Base(dest)
			// On Windows the original path disappears when the partial link is removed.
			info, err = os.Stat(dest)
			if err != nil {
				fail(w, 500, "无法读取已保存的文件")
				return
			}
			break
		}
	} else {
		keep = true
	}
	file := &item{token(), name, d.Name, d.ID, n, time.Now().UnixMilli(), saved, info}
	r.files = append(r.files, file)
	reply(w, file)
}
func (r *room) remove(w http.ResponseWriter, q *http.Request, d *device) {
	r.Lock()
	defer r.Unlock()
	for i, f := range r.files {
		if f.ID != q.PathValue("id") {
			continue
		}
		if !d.Owner && f.By != d.ID {
			fail(w, 403, "无权移除")
			return
		}
		if f.By == r.owner.ID {
			os.Remove(f.path)
		}
		r.files = append(r.files[:i], r.files[i+1:]...)
		w.WriteHeader(204)
		return
	}
	fail(w, 404, "文件已移除")
}
func (f *item) reader() *os.File {
	fp, err := os.Open(f.path)
	if err != nil {
		return nil
	}
	stat, err := fp.Stat()
	if err != nil || !os.SameFile(stat, f.info) || stat.Size() != f.Size || !stat.ModTime().Equal(f.info.ModTime()) {
		fp.Close()
		return nil
	}
	return fp
}
func (r *room) download(w http.ResponseWriter, q *http.Request, d *device) {
	r.Lock()
	var file *item
	for _, f := range r.files {
		if f.ID == q.PathValue("id") {
			file = f
			break
		}
	}
	r.Unlock()
	if file == nil {
		fail(w, 404, "文件已停止共享")
		return
	}
	fp := file.reader()
	if fp == nil {
		fail(w, 410, "文件已移动或更改")
		return
	}
	defer fp.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	http.ServeContent(w, q, file.Name, file.info.ModTime(), fp)
}
func (r *room) zip(w http.ResponseWriter, q *http.Request, d *device) {
	ids := strings.Split(q.URL.Query().Get("ids"), ",")
	if len(ids) > 100 {
		fail(w, 400, "一次最多打包 100 个文件")
		return
	}
	r.Lock()
	files := map[string]*item{}
	for _, f := range r.files {
		files[f.ID] = f
	}
	r.Unlock()
	inputs := make([]*os.File, 0, len(ids))
	for _, id := range ids {
		f := files[id]
		if f == nil {
			fail(w, 404, "文件已停止共享")
			return
		}
		fp := f.reader()
		if fp == nil {
			fail(w, 410, "文件已移动或更改")
			return
		}
		defer fp.Close()
		inputs = append(inputs, fp)
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=QingChuan-"+strconv.FormatInt(time.Now().Unix(), 10)+".zip")
	z := zip.NewWriter(w)
	used := map[string]bool{}
	for i, fp := range inputs {
		f := files[ids[i]]
		name := f.Name
		for k := 1; used[strings.ToLower(name)]; k++ {
			name = numbered(f.Name, k)
		}
		used[strings.ToLower(name)] = true
		out, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: f.info.ModTime()})
		if err != nil {
			panic(http.ErrAbortHandler)
		}
		if n, err := io.Copy(out, fp); err != nil || n != f.Size {
			panic(http.ErrAbortHandler)
		}
	}
	if z.Close() != nil {
		panic(http.ErrAbortHandler)
	}
}
