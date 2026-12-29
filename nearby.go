package main

import (
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Discovery only announces an ephemeral public identifier and display information.
// The source address comes from the datagram. Never accept an advertised URL.
const protocol = "qingchuan/1"
const lifetime = 13 * time.Second

var group = net.UDPAddr{IP: net.IPv4(239, 255, 87, 89), Port: 48789}

type announcement struct {
	Protocol string `json:"protocol"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	OS       string `json:"os"`
	Port     int    `json:"port"`
	Bye      bool   `json:"bye,omitempty"`
}
type peer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	OS      string `json:"os"`
	Address string `json:"address"`
	seen    time.Time
}
type nearby struct {
	ID             string
	ready, visible bool
	peers          map[string]peer
	wake           chan struct{}
	requests       map[string]*approval
	recent         map[string]time.Time
}

func newNearby() *nearby {
	return &nearby{ID: token(), visible: true, peers: map[string]peer{}, wake: make(chan struct{}, 1), requests: map[string]*approval{}, recent: map[string]time.Time{}}
}
func displayName(name string) string {
	name = strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			return -1
		}
		return c
	}, name))
	if len([]rune(name)) > 32 {
		name = string([]rune(name)[:32])
	}
	return name
}
func (r *room) packet(bye bool) []byte {
	_, value, _ := net.SplitHostPort(r.addr)
	port, _ := strconv.Atoi(value)
	b, _ := json.Marshal(announcement{protocol, r.near.ID, r.owner.Name, runtime.GOOS, port, bye})
	return b
}
func (r *room) receive(data []byte, ip net.IP) {
	if ip.To4() == nil || r.network == nil || !r.network.Contains(ip) || !ip.IsPrivate() {
		return
	}
	var a announcement
	if len(data) > 768 || json.Unmarshal(data, &a) != nil || a.Protocol != protocol || a.ID == r.near.ID || len(a.ID) != 48 || a.Port < 1024 || a.Port > 65535 {
		return
	}
	if _, err := hex.DecodeString(a.ID); err != nil {
		return
	}
	name := displayName(a.Name)
	if name == "" {
		return
	}
	if a.OS != "darwin" && a.OS != "windows" {
		a.OS = "other"
	}
	addr := net.JoinHostPort(ip.String(), strconv.Itoa(a.Port))
	if addr == r.addr {
		return
	}
	r.Lock()
	defer r.Unlock()
	peers := r.near.peers
	if a.Bye {
		if peers[a.ID].Address == addr {
			delete(peers, a.ID)
		}
		return
	}
	if _, ok := peers[a.ID]; !ok && len(peers) >= 128 {
		return
	}
	peers[a.ID] = peer{a.ID, name, a.OS, addr, time.Now()}
}
func discoveryInterface(ip net.IP) *net.Interface {
	interfaces, _ := net.Interfaces()
	for _, i := range interfaces {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
				return &i
			}
		}
	}
	return nil
}
func (r *room) discover() func() {
	noop := func() {}
	if r.network == nil || r.local == r.addr {
		return noop
	}
	i := discoveryInterface(r.network.IP)
	if i == nil {
		return noop
	}
	conn, err := net.ListenMulticastUDP("udp4", i, &group)
	if err != nil {
		return noop
	}
	enableLocalPeers(conn)
	done := make(chan struct{})
	finished := make(chan struct{})
	hello, bye := r.packet(false), r.packet(true)
	go func() {
		var buf [769]byte
		for {
			n, src, e := conn.ReadFromUDP(buf[:])
			if e != nil {
				return
			}
			r.receive(buf[:n], src.IP)
		}
	}()
	go func() {
		defer close(finished)
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		send := func(b []byte) bool {
			conn.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
			_, err := conn.WriteToUDP(b, &group)
			return err == nil
		}
		announced := false
		for {
			r.Lock()
			visible := r.near.visible
			r.Unlock()
			ok := true
			if visible {
				ok = send(hello)
				announced = announced || ok
			} else if announced {
				send(bye)
				announced = false
			}
			r.Lock()
			r.near.ready = ok
			r.Unlock()
			select {
			case <-ticker.C:
			case <-r.near.wake:
			case <-done:
				if announced {
					send(bye)
				}
				conn.Close()
				return
			}
		}
	}()
	return func() { close(done); <-finished }
}

type approval struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	IP               string `json:"ip"`
	Check            string `json:"check"`
	ticket, decision string
	expires          time.Time
}

func (n *nearby) expire() {
	now := time.Now()
	for k, p := range n.peers {
		if now.Sub(p.seen) > lifetime {
			delete(n.peers, k)
		}
	}
	for k, a := range n.requests {
		if now.After(a.expires) {
			delete(n.requests, k)
		}
	}
	for k, at := range n.recent {
		if now.Sub(at) > 5*time.Second {
			delete(n.recent, k)
		}
	}
}

// Called under the room lock. Only the local owner gets the nearby list.
func (n *nearby) state(v map[string]any) {
	n.expire()
	peers := []peer{}
	for _, p := range n.peers {
		peers = append(peers, p)
	}
	sort.Slice(peers, func(i, j int) bool {
		if peers[i].Name == peers[j].Name {
			return peers[i].Address < peers[j].Address
		}
		return peers[i].Name < peers[j].Name
	})
	pending := []approval{}
	for _, a := range n.requests {
		if a.decision == "" {
			pending = append(pending, *a)
		}
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].expires.Before(pending[j].expires) })
	v["peers"] = peers
	v["pending"] = pending
	v["discoverable"] = n.visible
	v["discoveryReady"] = n.ready
}
func (r *room) visibility(w http.ResponseWriter, q *http.Request, d *device) {
	var v struct{ Visible bool }
	if json.NewDecoder(http.MaxBytesReader(w, q.Body, 256)).Decode(&v) != nil {
		fail(w, 400, "请求无效")
		return
	}
	r.Lock()
	defer r.Unlock()
	r.near.visible = v.Visible
	if !v.Visible {
		clear(r.near.requests)
	}
	select {
	case r.near.wake <- struct{}{}:
	default:
	}
	w.WriteHeader(204)
}
func (r *room) ask(w http.ResponseWriter, q *http.Request) {
	var v struct{ Target, Name string }
	if json.NewDecoder(http.MaxBytesReader(w, q.Body, 1024)).Decode(&v) != nil {
		fail(w, 400, "请求无效")
		return
	}
	ip, _, _ := net.SplitHostPort(q.RemoteAddr)
	r.Lock()
	defer r.Unlock()
	n := r.near
	if q.Host == r.local || !n.visible || v.Target != n.ID {
		fail(w, 403, "对方已关闭发现或已重启，请重新查找")
		return
	}
	if r.members[r.key(q)] != nil {
		reply(w, map[string]bool{"joined": true})
		return
	}
	n.expire()
	if _, ok := n.recent[ip]; ok || len(n.requests) >= 32 {
		fail(w, 429, "连接请求过多，请稍后再试")
		return
	}
	for _, a := range n.requests {
		if a.IP == ip && a.decision == "" {
			fail(w, 409, "已有待确认的请求，请稍后再试")
			return
		}
	}
	name := displayName(v.Name)
	if name == "" {
		fail(w, 400, "请输入设备名")
		return
	}
	a := &approval{ID: token(), Name: name, IP: ip, Check: pin(), ticket: token(), expires: time.Now().Add(60 * time.Second)}
	n.recent[ip] = time.Now()
	n.requests[a.ID] = a
	reply(w, map[string]string{"id": a.ID, "ticket": a.ticket, "check": a.Check, "host": r.owner.Name})
}
func (r *room) decide(w http.ResponseWriter, q *http.Request, d *device) {
	var v struct {
		ID    string
		Allow bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, q.Body, 256)).Decode(&v) != nil {
		fail(w, 400, "请求无效")
		return
	}
	r.Lock()
	defer r.Unlock()
	r.near.expire()
	a := r.near.requests[v.ID]
	if a == nil || a.decision != "" {
		fail(w, 410, "请求已过期或已处理")
		return
	}
	if v.Allow {
		a.decision = "allow"
	} else {
		a.decision = "deny"
	}
	a.expires = time.Now().Add(20 * time.Second)
	w.WriteHeader(204)
}
func (r *room) poll(w http.ResponseWriter, q *http.Request) {
	var v struct {
		ID, Ticket string
		Cancel     bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, q.Body, 512)).Decode(&v) != nil {
		fail(w, 400, "请求无效")
		return
	}
	ip, _, _ := net.SplitHostPort(q.RemoteAddr)
	r.Lock()
	defer r.Unlock()
	n := r.near
	n.expire()
	a := n.requests[v.ID]
	if a == nil || a.ticket != v.Ticket || a.IP != ip || q.Host == r.local {
		fail(w, 410, "请求已失效，请重新连接")
		return
	}
	if v.Cancel {
		delete(n.requests, a.ID)
		w.WriteHeader(204)
		return
	}
	if a.decision == "" {
		reply(w, map[string]bool{"joined": false})
		return
	}
	delete(n.requests, a.ID)
	if a.decision != "allow" {
		fail(w, 403, "对方拒绝了本次连接")
		return
	}
	if len(r.members) >= 128 {
		fail(w, 429, "空间已满")
		return
	}
	key := token()
	r.members[key] = &device{ID: token(), Name: a.Name, seen: time.Now()}
	http.SetCookie(w, &http.Cookie{Name: r.cookie, Value: key, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	reply(w, map[string]bool{"joined": true})
}
