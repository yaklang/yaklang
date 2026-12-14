package utils

import (
	_ "github.com/yaklang/yaklang/common/utils/arptable"
	"net"
	"strings"
	"sync"
)

var (
	TargetIsLoopback = Errorf("loopback")
)

var (
	ipLoopbackOnce sync.Once
	ipLoopback     = make(map[string]interface{})
)

func ensureIPLoopback() {
	ipLoopbackOnce.Do(func() {
		addrs, err := net.Interfaces()
		if err != nil {
			return
		}
		for _, i := range addrs {
			ret, _ := i.Addrs()
			for _, addr := range ret {
				ipNet, ok := addr.(*net.IPNet)
				if ok {
					ipLoopback[ipNet.IP.String()] = ipNet
				}
			}
		}
	})
}

func IsLoopback(t string) bool {
	ipInstance := net.ParseIP(FixForParseIP(t))
	if ipInstance != nil {
		if ipInstance.IsLoopback() {
			return true
		}
	}

	if strings.HasPrefix(FixForParseIP(t), "127.") {
		return true
	} else {
		ensureIPLoopback()
		_, ok := ipLoopback[FixForParseIP(t)]
		return ok
	}
}
