package main

import (
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

type Addr struct {
	IP    string `json:"ip"`
	URL   string `json:"url"`
	Label string `json:"label"`
	score int
}

var (
	addrMu sync.RWMutex
	addrs  []Addr
)

func currentAddrs() []Addr {
	addrMu.RLock()
	defer addrMu.RUnlock()
	return append([]Addr(nil), addrs...)
}

func remoteURL() string {
	a := currentAddrs()
	if len(a) == 0 {
		return fmt.Sprintf("http://localhost:%d", port)
	}
	return a[0].URL
}

func linkFor(a Addr) string {
	return a.URL + "/?code=" + settings.RemoteCode
}

func remoteLink() string {
	return remoteURL() + "/?code=" + settings.RemoteCode
}

func ifaceLabel(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "wi-fi"), strings.Contains(n, "wifi"), strings.Contains(n, "wlan"), strings.HasPrefix(n, "wl"):
		return "Wi-Fi"
	case strings.HasPrefix(n, "usb"), strings.HasPrefix(n, "enx"), strings.Contains(n, "rndis"):
		return "USB to phone"
	case strings.Contains(n, "ethernet"), strings.HasPrefix(n, "en"), strings.HasPrefix(n, "eth"):
		return "Cable network"
	}
	return name
}

func scanAddrs() []Addr {
	var list []Addr
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(ifc.Name)
		skip := false
		for _, bad := range []string{"docker", "veth", "br-", "virbr", "vbox", "vmnet", "vethernet", "wsl", "hyper-v", "tailscale", "zt", "tun", "tap", "loopback", "bluetooth"} {
			if strings.Contains(name, bad) {
				skip = true
			}
		}
		if skip {
			continue
		}
		base := 0
		label := ifaceLabel(ifc.Name)
		if label == "Wi-Fi" {
			base = 3
		}
		ifAddrs, _ := ifc.Addrs()
		for _, a := range ifAddrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipn.IP.To4()
			if ip4 == nil || ip4.IsLinkLocalUnicast() {
				continue
			}
			s, l := base, label
			switch {
			case ip4[0] == 172 && ip4[1] == 20 && ip4[2] == 10:
				s, l = 30, "iPhone hotspot"
			case ip4[0] == 192 && ip4[1] == 168 && ip4[2] == 137:
				s, l = 28, "This laptop's hotspot"
			case ip4[0] == 192 && ip4[1] == 168 && ip4[2] == 43:
				s, l = 28, "Android hotspot"
			case ip4[0] == 192 && ip4[1] == 168:
				s += 5
			case ip4[0] == 10:
				s += 4
			case ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31:
				s += 2
			}
			list = append(list, Addr{IP: ip4.String(), URL: fmt.Sprintf("http://%s:%d", ip4.String(), port), Label: l, score: s})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	seen := map[string]int{}
	for i := range list {
		seen[list[i].Label]++
		if seen[list[i].Label] > 1 {
			list[i].Label = fmt.Sprintf("%s %d", list[i].Label, seen[list[i].Label])
		}
	}
	if len(list) > 3 {
		list = list[:3]
	}
	return list
}

func sameAddrs(a, b []Addr) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].URL != b[i].URL || a[i].Label != b[i].Label {
			return false
		}
	}
	return true
}

func watchAddrs() {
	for range time.Tick(4 * time.Second) {
		next := scanAddrs()
		addrMu.Lock()
		changed := !sameAddrs(addrs, next)
		if changed {
			addrs = next
		}
		addrMu.Unlock()
		if changed {
			fmt.Println()
			fmt.Println("  The laptop's network changed. New phone link:")
			printAddrs()
			mu.Lock()
			broadcastLocked("info", map[string]any{"changed": true})
			mu.Unlock()
		}
	}
}

func printAddrs() {
	list := currentAddrs()
	if len(list) == 0 {
		fmt.Println()
		fmt.Println("  This laptop is not on a network yet. Connect it to Wi-Fi or your phone's hotspot.")
		fmt.Println("  The link appears here by itself once it's connected.")
		fmt.Println()
		return
	}
	if len(list) > 1 {
		fmt.Println("  This laptop is on more than one network. Use the one your phone is on:")
	}
	for _, a := range list {
		fmt.Println()
		fmt.Printf("  %s:  %s\n", a.Label, linkFor(a))
		fmt.Println()
		printQR(linkFor(a))
	}
	fmt.Println()
}
