package main

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestNearby(t *testing.T) {
	f := setup(t)
	packet := f.r.packet(false)
	var a announcement
	if err := json.Unmarshal(packet, &a); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(packet), "code") || strings.Contains(string(packet), f.r.secret) {
		t.Fatal("private data in announcement")
	}
	ip := net.ParseIP("192.168.1.52")
	f.r.receive(packet, ip)
	if len(f.r.near.peers) != 0 {
		t.Fatal("self")
	}
	a.ID = token()
	a.Name = "Windows"
	send := func(addr net.IP) { b, _ := json.Marshal(a); f.r.receive(b, addr) }
	send(net.ParseIP("192.168.2.90"))
	if len(f.r.near.peers) != 0 {
		t.Fatal("different subnet")
	}
	send(ip)
	send(ip)
	if len(f.r.near.peers) != 1 || f.r.near.peers[a.ID].Address != "192.168.1.52:8789" {
		t.Fatal("deduplication")
	}
	if strings.Contains(f.request(f.guest(t), "GET", "state", "", "").Body.String(), a.ID) {
		t.Fatal("visitor may not list nearby devices")
	}
	a.Bye = true
	send(ip)
	if len(f.r.near.peers) != 0 {
		t.Fatal("peer did not leave")
	}
	a.Bye = false
	send(ip)
	p := f.r.near.peers[a.ID]
	p.seen = time.Now().Add(-2 * lifetime)
	f.r.near.peers[a.ID] = p
	f.r.near.expire()
	if len(f.r.near.peers) != 0 {
		t.Fatal("stale peer")
	}
}
func TestAccessRequest(t *testing.T) {
	for _, mode := range []string{"allow", "deny", "cancel", "timeout", "hidden", "rotate"} {
		t.Run(mode, func(t *testing.T) {
			f := setup(t)
			g := f.guest(t)
			ask := fmt.Sprintf(`{"name":"Alice","target":"%s"}`, f.r.near.ID)
			w := f.request("", "POST", "ask", "", ask)
			var receipt struct{ ID, Ticket, Check string }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &receipt) != nil || receipt.Ticket == "" {
				t.Fatal("request failed")
			}
			if f.request("", "POST", "ask", "", ask).Code != 429 {
				t.Fatal("request rate")
			}
			owner := f.request(f.r.secret, "GET", "state", "", "").Body.String()
			if !strings.Contains(owner, receipt.Check) || strings.Contains(owner, receipt.Ticket) {
				t.Fatal("approval scope")
			}
			answer := fmt.Sprintf(`{"id":"%s","allow":%t}`, receipt.ID, mode == "allow")
			if f.request(g, "POST", "decide", "", answer).Code != 403 {
				t.Fatal("guest accepted request")
			}
			poll := fmt.Sprintf(`{"id":"%s","ticket":"%s"}`, receipt.ID, receipt.Ticket)
			if f.request("", "POST", "poll", "", strings.Replace(poll, receipt.Ticket, "wrong", 1)).Code != 410 {
				t.Fatal("bad ticket")
			}
			if !strings.Contains(f.request("", "POST", "poll", "", poll).Body.String(), "false") {
				t.Fatal("joined before approval")
			}
			want := 410
			switch mode {
			case "allow", "deny":
				if f.request(f.r.secret, "POST", "decide", "", answer).Code != 204 {
					t.Fatal("decision")
				}
				if mode == "allow" {
					want = 200
				} else {
					want = 403
				}
			case "cancel":
				f.request("", "POST", "poll", "", strings.Replace(poll, "}", `,"cancel":true}`, 1))
			case "timeout":
				f.r.near.requests[receipt.ID].expires = time.Now().Add(-time.Second)
			case "hidden":
				f.request(f.r.secret, "POST", "visibility", "", `{"visible":false}`)
				if f.request("", "POST", "ask", "", ask).Code != 403 {
					t.Fatal("visible")
				}
			case "rotate":
				f.request(f.r.secret, "POST", "reset", "", "")
			}
			res := f.request("", "POST", "poll", "", poll)
			if res.Code != want {
				t.Fatal(res.Code, want)
			}
			if mode == "allow" {
				if f.request(res.Result().Cookies()[0].Value, "GET", "state", "", "").Code != 200 {
					t.Fatal("guest could not join")
				}
			} else if len(res.Result().Cookies()) != 0 {
				t.Fatal("issued unauthorized cookie")
			}
			if f.request("", "POST", "poll", "", poll).Code != 410 {
				t.Fatal("ticket can be reused")
			}
		})
	}
}
