package main

import (
	"net"
	"sort"
)

// networkURLs lists the http:// URLs other devices on the network (e.g. the
// field app on a phone) can use to reach this server. It is empty when the
// server listens on a specific host such as 127.0.0.1.
func networkURLs(listenAddr string) []string {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return nil
	}
	if host != "" && host != "0.0.0.0" && host != "::" {
		return []string{"http://" + net.JoinHostPort(host, port)}
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var urls []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			// IPv4 only (what people type into a phone); skip link-local 169.254.x.x.
			if ip == nil || ip.IsLinkLocalUnicast() {
				continue
			}
			urls = append(urls, "http://"+net.JoinHostPort(ip.String(), port))
		}
	}
	// Private Wi-Fi/LAN addresses (192.168.x, 10.x, 172.16-31.x) first.
	sort.SliceStable(urls, func(i, j int) bool {
		return isPrivate(urls[i]) && !isPrivate(urls[j])
	})
	return urls
}

func isPrivate(u string) bool {
	host, _, err := net.SplitHostPort(u[len("http://"):])
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsPrivate()
}
