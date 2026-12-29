package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const local = "127.0.0.1:8789"
const remote = "192.168.1.21:8789"

type fixture struct {
	r *room
	h http.Handler
}

func setup(t *testing.T) fixture {
	_, n, _ := net.ParseCIDR("192.168.1.21/24")
	r := newRoom(local, remote, t.TempDir(), t.TempDir(), n)
	return fixture{r, r.handler()}
}
func (f fixture) request(key, method, path, name, content string) *httptest.ResponseRecorder {
	host, ip := remote, "192.168.1.52:1234"
	if key == f.r.secret {
		host, ip = local, "127.0.0.1:1234"
	}
	q := httptest.NewRequest(method, "http://"+host+"/api/"+path, strings.NewReader(content))
	q.RemoteAddr = ip
	q.Header.Set("X-Qingchuan", "1")
	if name != "" {
		q.Header.Set("X-File-Name", url.PathEscape(name))
	}
	q.AddCookie(&http.Cookie{Name: f.r.cookie, Value: key})
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, q)
	return w
}
func (f fixture) guest(t *testing.T) string {
	t.Helper()
	w := f.request("", "POST", "login", "", fmt.Sprintf(`{"code":"%s","name":"Windows"}`, f.r.pin))
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
	return w.Result().Cookies()[0].Value
}
func TestRoomPermissions(t *testing.T) {
	f := setup(t)
	g := f.guest(t)
	if f.request("", "GET", "state", "", "").Code != 401 {
		t.Fatal("anonymous access")
	}
	for _, p := range []string{"reset", "folder", "stop", "reopen"} {
		if f.request(g, "POST", p, "", "").Code != 403 {
			t.Fatal(p)
		}
	}
	if f.request(g, "GET", "qr", "", "").Code != 403 {
		t.Fatal("guest QR")
	}
	w := f.request(g, "GET", "state", "", "")
	if w.Code != 200 || strings.Contains(w.Body.String(), `"code"`) || strings.Contains(w.Body.String(), f.r.folder) {
		t.Fatal("guest state")
	}
	old := f.r.pin
	if f.request(f.r.secret, "POST", "reset", "", "").Code != 204 || old == f.r.pin {
		t.Fatal("rotate failed")
	}
	if f.request(g, "GET", "state", "", "").Code != 401 {
		t.Fatal("stale session")
	}
	if f.request("", "POST", "login", "", fmt.Sprintf(`{"code":"%s","name":"guest"}`, old)).Code != 403 {
		t.Fatal("stale code")
	}
	for i := 0; i < 6; i++ {
		w = f.request("", "POST", "login", "", `{"code":"wrong"}`)
	}
	if w.Code != 429 {
		t.Fatal("missing rate limit")
	}
}
func TestScope(t *testing.T) {
	f := setup(t)
	for _, tc := range [][3]string{
		{remote, "192.168.2.12:523", ""},
		{local, "192.168.1.33:523", ""},
		{"wrong.invalid", "192.168.1.33:523", ""},
		{remote, "192.168.1.33:523", "http://wrong.invalid"},
	} {
		req := httptest.NewRequest("GET", "http://"+tc[0]+"/", nil)
		req.RemoteAddr = tc[1]
		req.Header.Set("Origin", tc[2])
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal(tc, w.Code)
		}
	}
}
func TestFiles(t *testing.T) {
	f := setup(t)
	g := f.guest(t)
	const name = "样本 + a.txt"
	const content = "轻传\x00\x01"
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := f.request(g, "POST", "upload", name, content)
			if w.Code != 200 {
				t.Error(w.Code)
			}
		}()
	}
	wg.Wait()
	if len(f.r.files) != 8 {
		t.Fatal(len(f.r.files))
	}
	for i := 0; i < 8; i++ {
		b, err := os.ReadFile(filepath.Join(f.r.folder, numbered(name, i)))
		if err != nil || string(b) != content {
			t.Fatal(i, err)
		}
	}
	first := f.r.files[0]
	w := f.request(f.r.secret, "POST", "upload", name, content)
	var own item
	if json.Unmarshal(w.Body.Bytes(), &own) != nil || own.ID == "" {
		t.Fatal(w.Code)
	}
	if f.request(g, "POST", "remove/"+own.ID, "", "").Code != 403 {
		t.Fatal("ownership")
	}
	if f.request(g, "GET", "file/"+own.ID, "", "").Body.String() != content {
		t.Fatal("download")
	}
	w = f.request(g, "GET", "zip?ids="+first.ID+","+own.ID, "", "")
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(z.File) != 2 || z.File[0].Name == z.File[1].Name {
		t.Fatal("zip", err)
	}
	if err = os.WriteFile(first.path, []byte("changed file"), 0600); err != nil {
		t.Fatal(err)
	}
	if f.request(g, "GET", "file/"+first.ID, "", "").Code != 410 {
		t.Fatal("changed file remained shared")
	}
	if f.request(f.r.secret, "POST", "reset", "", "").Code != 204 {
		t.Fatal("reset")
	}
	entries, _ := os.ReadDir(f.r.folder)
	temp, _ := os.ReadDir(f.r.temp)
	if len(entries) != 8 || len(temp) != 0 {
		t.Fatal("cleanup")
	}
}
func TestSafeNames(t *testing.T) {
	for _, s := range []string{"../../秘密", "..\\folder\\test", "a:b", "http://test", "..", "  ", strings.Repeat("文", 200) + ".txt"} {
		v := filename(s)
		if !filepath.IsLocal(v) || strings.ContainsAny(v, "/\\:") || len(v) > 220 {
			t.Fatal(v)
		}
	}
}
