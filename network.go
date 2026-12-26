package main

import (
	"errors"
	"net"
	"strings"
)

// Adapters made by virtual machines, containers and VPNs. A phone on the
// Wi-Fi can't reach their addresses.
var virtualAdapters = []string{
	"vethernet", "virtualbox", "vmware", "vmnet", "docker", "br-", "veth",
	"wsl", "hyper-v", "tailscale", "zerotier", "hamachi", "tun", "tap", "wg",
	"vpn", "utun", "bluetooth",
}

type address struct {
	ip      net.IP
	adapter string
}

func isVirtual(adapter string) bool {
	adapter = strings.ToLower(adapter)
	for _, v := range virtualAdapters {
		if strings.Contains(adapter, v) {
			return true
		}
	}
	return false
}

// rank says how likely a phone can reach an address. Lower is better.
func rank(a address, outbound net.IP) int {
	n := 0
	if !a.ip.Equal(outbound) {
		n++
	}
	if !a.ip.IsPrivate() {
		n += 2
	}
	if isVirtual(a.adapter) {
		n += 4
	}
	return n
}

// localAddresses lists this computer's IPv4 addresses, best guess first.
func localAddresses() ([]address, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	outbound := outboundIP()
	var found []address
	for _, in := range interfaces {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := in.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok || ipnet.IP.To4() == nil || ipnet.IP.IsLinkLocalUnicast() {
				continue
			}
			found = append(found, address{ipnet.IP.To4(), in.Name})
		}
	}
	if len(found) == 0 {
		return nil, errors.New("this computer is not connected to a network")
	}
	best := 0
	for i := range found {
		if rank(found[i], outbound) < rank(found[best], outbound) {
			best = i
		}
	}
	found[0], found[best] = found[best], found[0]
	return found, nil
}

// outboundIP is the address used to reach the internet. Connecting a UDP
// socket only looks up the route, it doesn't send anything.
func outboundIP() net.IP {
	conn, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return nil
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP
}
