package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web
var assets embed.FS

type device struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Owner bool   `json:"owner"`
	seen  time.Time
}
type item struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Sender string `json:"sender"`
	By     string `json:"by"`
	Size   int64  `json:"size"`
	Time   int64  `json:"time"`
	path   string
	info   os.FileInfo
}
type attempt struct {
	start time.Time
	count int
}
type room struct {
	near *nearby
	sync.Mutex
	addr, local, pin, secret, folder, temp, cookie string
	network                                        *net.IPNet
	members                                        map[string]*device
	owner                                          *device
	tries                                          map[string]attempt
	files                                          []*item
	slots                                          chan struct{}
	stop                                           chan struct{}
	exit                                           sync.Once
}

func token() string {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func pin() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n)
}
func newRoom(local, addr, folder, temp string, network *net.IPNet) *room {
	_, port, _ := net.SplitHostPort(local)
	r := &room{near: newNearby(), local: local, addr: addr, network: network, folder: folder, temp: temp, cookie: "qc_" + port,
		secret: token(), pin: pin(), members: map[string]*device{}, tries: map[string]attempt{}, slots: make(chan struct{}, 8), stop: make(chan struct{})}
	name, _ := os.Hostname()
	name = displayName(strings.TrimSuffix(name, ".local"))
	if name == "" {
		name = "主机"
	}
	r.owner = &device{ID: token(), Name: name, Owner: true, seen: time.Now()}
	r.members[r.secret] = r.owner
	return r
}
func open(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		if strings.HasPrefix(target, "http://") {
			cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", target)
		} else {
			cmd = exec.Command("explorer.exe", target)
		}
	case "darwin":
		cmd = exec.Command("/usr/bin/open", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
func (r *room) launch() error { return open("http://" + r.local + "/#host=" + r.secret) }
func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, code int, msg string) { http.Error(w, msg, code) }
func (r *room) login(w http.ResponseWriter, q *http.Request, ip string, local bool) {
	var in struct{ Host, Code, Name string }
	if json.NewDecoder(http.MaxBytesReader(w, q.Body, 2048)).Decode(&in) != nil {
		fail(w, 400, "请求无效")
		return
	}
	r.Lock()
	defer r.Unlock()
	key := in.Host
	if key != "" {
		if !local || key != r.secret {
			fail(w, 403, "启动链接已失效")
			return
		}
	} else {
		a := r.tries[ip]
		if time.Since(a.start) > time.Minute {
			a = attempt{start: time.Now()}
		}
		if a.count >= 6 {
			fail(w, 429, "尝试次数过多，请一分钟后再试")
			return
		}
		if in.Code != r.pin {
			a.count++
			r.tries[ip] = a
			fail(w, 403, "连接码错误，请重新输入")
			return
		}
		if existing := r.members[r.key(q)]; existing != nil {
			existing.seen = time.Now()
			w.WriteHeader(204)
			return
		}
		if len(r.members) >= 128 {
			fail(w, 429, "房间已满，请联系发起人")
			return
		}
		name := strings.TrimSpace(in.Name)
		if name == "" || len([]rune(name)) > 32 {
			fail(w, 400, "请输入 1 至 32 个字符的设备名称")
			return
		}
		key = token()
		r.members[key] = &device{ID: token(), Name: name, seen: time.Now()}
	}
	http.SetCookie(w, &http.Cookie{Name: r.cookie, Value: key, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(204)
}
func (r *room) handler() http.Handler {
	m := http.NewServeMux()
	web, _ := fs.Sub(assets, "web")
	m.Handle("GET /", http.FileServerFS(web))
	m.HandleFunc("POST /api/login", func(w http.ResponseWriter, q *http.Request) {
		ip, _, _ := net.SplitHostPort(q.RemoteAddr)
		r.login(w, q, ip, q.Host == r.local)
	})
	m.HandleFunc("POST /api/reopen", func(w http.ResponseWriter, q *http.Request) {
		if q.Host != r.local {
			fail(w, 403, "仅限本机")
			return
		}
		if err := r.launch(); err != nil {
			fail(w, 500, "无法打开浏览器")
			return
		}
		w.WriteHeader(204)
	})
	m.HandleFunc("POST /api/ask", r.ask)
	m.HandleFunc("POST /api/poll", r.poll)
	m.HandleFunc("POST /api/decide", r.auth(true, r.decide))
	m.HandleFunc("POST /api/visibility", r.auth(true, r.visibility))
	m.HandleFunc("GET /api/state", r.auth(false, r.state))
	m.HandleFunc("GET /api/qr", r.auth(true, r.qr))
	m.HandleFunc("POST /api/upload", r.auth(false, r.upload))
	m.HandleFunc("GET /api/file/{id}", r.auth(false, r.download))
	m.HandleFunc("GET /api/zip", r.auth(false, r.zip))
	m.HandleFunc("POST /api/remove/{id}", r.auth(false, r.remove))
	m.HandleFunc("POST /api/leave", r.auth(false, func(w http.ResponseWriter, q *http.Request, d *device) {
		if !d.Owner {
			r.Lock()
			delete(r.members, r.key(q))
			r.Unlock()
		}
		w.WriteHeader(204)
	}))
	m.HandleFunc("POST /api/reset", r.auth(true, func(w http.ResponseWriter, q *http.Request, d *device) {
		r.Lock()
		defer r.Unlock()
		clear(r.near.requests)
		old := r.pin
		for old == r.pin {
			r.pin = pin()
		}
		r.members = map[string]*device{r.secret: r.owner}
		for _, f := range r.files {
			if f.By == d.ID {
				os.Remove(f.path)
			}
		}
		r.files = nil
		w.WriteHeader(204)
	}))
	m.HandleFunc("POST /api/folder", r.auth(true, func(w http.ResponseWriter, q *http.Request, d *device) {
		if open(r.folder) != nil {
			fail(w, 500, "请在下载目录中打开「轻传接收」")
			return
		}
		w.WriteHeader(204)
	}))
	m.HandleFunc("POST /api/stop", r.auth(true, func(w http.ResponseWriter, q *http.Request, d *device) {
		w.WriteHeader(204)
		r.exit.Do(func() { close(r.stop) })
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'")
		ip, _, _ := net.SplitHostPort(q.RemoteAddr)
		local := q.Host == r.local && net.ParseIP(ip).IsLoopback()
		if !local && (q.Host != r.addr || r.network == nil || !net.ParseIP(ip).IsPrivate() || !r.network.Contains(net.ParseIP(ip))) {
			fail(w, 403, "仅允许本机与同一局域网访问")
			return
		}
		if o := q.Header.Get("Origin"); o != "" && o != "http://"+q.Host {
			fail(w, 403, "来源无效")
			return
		}
		if q.Method == "POST" && q.Header.Get("X-Qingchuan") != "1" {
			fail(w, 403, "请求无效")
			return
		}
		m.ServeHTTP(w, q)
	})
}
func (r *room) key(q *http.Request) string {
	if c, err := q.Cookie(r.cookie); err == nil {
		return c.Value
	}
	return ""
}
func (r *room) auth(owner bool, fn func(http.ResponseWriter, *http.Request, *device)) http.HandlerFunc {
	return func(w http.ResponseWriter, q *http.Request) {
		r.Lock()
		d := r.members[r.key(q)]
		if d != nil {
			d.seen = time.Now()
		}
		r.Unlock()
		if d == nil {
			fail(w, 401, "请重新加入房间")
			return
		}
		if (d.Owner && q.Host != r.local) || (owner && !d.Owner) {
			fail(w, 403, "仅限发起人操作")
			return
		}
		fn(w, q, d)
	}
}
func (r *room) state(w http.ResponseWriter, q *http.Request, d *device) {
	r.Lock()
	people := []device{}
	for k, p := range r.members {
		if time.Since(p.seen) < 75*time.Second || p.Owner {
			people = append(people, *p)
		} else if time.Since(p.seen) > 12*time.Hour {
			delete(r.members, k)
		}
	}
	v := map[string]any{"me": *d, "people": people, "files": append([]*item{}, r.files...), "host": r.owner.Name}
	if d.Owner {
		r.near.state(v)
		v["code"] = r.pin
		v["address"] = r.addr
		v["folder"] = r.folder
		v["offline"] = r.network == nil
		v["testing"] = r.network != nil && r.addr == r.local
	}
	r.Unlock()
	reply(w, v)
}
func chooseNetwork(ip string) *net.IPNet {
	ifaces, _ := net.Interfaces()
	var best *net.IPNet
	rank := -1
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
				continue
			}
			if ip != "" {
				if n.IP.String() == ip {
					return n
				}
				continue
			}
			name := strings.ToLower(i.Name)
			score := 1
			if strings.Contains(name, "wi-fi") || strings.Contains(name, "无线") {
				score = 4
			} else if strings.HasPrefix(name, "en") || strings.Contains(name, "ethernet") || strings.Contains(name, "以太网") {
				score = 3
			}
			if strings.Contains(name, "virtual") || strings.Contains(name, "vethernet") || strings.Contains(name, "vmware") || strings.Contains(name, "vpn") || strings.Contains(name, "tun") || strings.HasPrefix(name, "bridge") {
				continue
			}
			if score > rank {
				rank = score
				best = n
			}
		}
	}
	return best
}
func reopen(addr string) bool {
	c := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	q, _ := http.NewRequest("POST", "http://"+addr+"/api/reopen", nil)
	q.Header.Set("X-Qingchuan", "1")
	res, err := c.Do(q)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == 204
}
func run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	folder := flag.String("dir", filepath.Join(home, "Downloads", "轻传接收"), "接收目录")
	port := flag.Int("port", 8789, "端口")
	addr := flag.String("ip", "", "指定本机局域网 IPv4")
	localOnly := flag.Bool("local", false, "仅本机")
	alias := flag.String("name", "", "本机显示名")
	hidden := flag.Bool("hidden", false, "启动时不向局域网宣告本机")
	noOpen := flag.Bool("no-open", false, "不自动打开浏览器")
	flag.Parse()
	if *port < 1 || *port > 65535 {
		return errors.New("无效端口")
	}
	local := "127.0.0.1:" + strconv.Itoa(*port)
	l, err := net.Listen("tcp4", local)
	if err != nil {
		if !*noOpen && reopen(local) {
			return nil
		}
		return err
	}
	defer l.Close()
	network := chooseNetwork(*addr)
	if *localOnly {
		network = nil
	} else if *addr != "" && network == nil {
		return errors.New("没有找到指定的局域网地址")
	}
	remote := local
	var lan net.Listener
	if network != nil {
		remote = net.JoinHostPort(network.IP.String(), strconv.Itoa(*port))
		lan, err = net.Listen("tcp4", remote)
		if err != nil {
			return err
		}
		defer lan.Close()
	}
	dir, err := filepath.Abs(*folder)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "qingchuan-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if *localOnly {
		_, network, _ = net.ParseCIDR("127.0.0.1/32")
	}
	r := newRoom(local, remote, dir, tmp, network)
	if name := displayName(*alias); name != "" {
		r.owner.Name = name
	}
	r.near.visible = !*hidden
	stopDiscovery := r.discover()
	defer stopDiscovery()
	srv := &http.Server{Handler: r.handler(), ReadHeaderTimeout: 8 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32768}
	errs := make(chan error, 2)
	go func() { errs <- srv.Serve(l) }()
	if lan != nil {
		go func() { errs <- srv.Serve(lan) }()
	}
	if *noOpen {
		fmt.Println("http://" + local + "/#host=" + r.secret)
	} else if err = r.launch(); err != nil {
		srv.Close()
		return err
	}
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
loop:
	for {
		select {
		case <-r.stop:
			break loop
		case <-interrupts:
			break loop
		case err = <-errs:
			break loop
		case <-ticker.C:
			r.Lock()
			idle := time.Since(r.owner.seen) > 10*time.Minute
			r.Unlock()
			if idle && len(r.slots) == 0 {
				break loop
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if srv.Shutdown(ctx) != nil {
		srv.Close()
	}
	return err
}
func main() {
	if err := run(); err != nil {
		log.Println(err)
		if !strings.Contains(strings.Join(os.Args, " "), "no-open") {
			showError(err)
		}
		os.Exit(1)
	}
}
func showError(err error) {
	f, e := os.CreateTemp("", "QingChuan-*.txt")
	if e != nil {
		return
	}
	io.WriteString(f, "轻传启动失败，请检查 8789 端口是否被占用、下载目录是否可写。\n"+err.Error())
	f.Close()
	open(f.Name())
}
