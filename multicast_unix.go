//go:build !windows

package main

import (
	"net"
	"syscall"
)

// Allow separately launched instances on the same host to discover each other.
func enableLocalPeers(c *net.UDPConn) {
	if raw, err := c.SyscallConn(); err == nil {
		raw.Control(func(fd uintptr) { syscall.SetsockoptByte(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_LOOP, 1) })
	}
}
