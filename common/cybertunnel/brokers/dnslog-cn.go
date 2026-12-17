package dnslogbrokers

import (
	"encoding/json"
	"github.com/davecgh/go-spew/spew"
	"github.com/yaklang/yaklang/common/cybertunnel/tpb"
	"github.com/yaklang/yaklang/common/go-funk"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/mutate"
	"github.com/yaklang/yaklang/common/netx"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"strings"
	"time"
)

type dnslogCNBroker struct {
}

func (d *dnslogCNBroker) Require(timeout time.Duration, proxy ...string) (domain, token string, err error) {
	var r string
	var samples, _ = mutate.FuzzTagExec(`{{randint(10000, 99999)}}{{randint(10000, 99999)}}{{randint(10000, 99999)}}{{randint(1000, 9999)}}`)
	if len(samples) > 0 {
		r = samples[0]
	}

	netx.LookupFirst(`dnslog.cn`, netx.WithTimeout(5*time.Second))
	packet := []byte(`GET /getdomain.php?t=0.06596369931824886 HTTP/1.1
Host: dnslog.cn
Accept: */*
Accept-Encoding: gzip, deflate
Accept-Language: zh-CN,zh;q=0.9
Referer: http://dnslog.cn/
User-Agent: Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/114.0.0.0 Safari/537.36

`)
	packet = lowhttp.ReplaceHTTPPacketQueryParam(packet, "t", `0.`+r)
	rsp, err := lowhttp.HTTP(
		lowhttp.WithRequest(packet),
		lowhttp.WithTimeout(timeout),
		lowhttp.WithProxy(proxy...),
		lowhttp.WithDNSServers([]string{"1.1.1.1", "223.5.5.5"}),
	)
	if err != nil {
		return "", "", utils.Errorf("fetch dnslog.cn token failed: %s", err)
	}

	_, body := lowhttp.SplitHTTPPacketFast(rsp.RawPacket)
	subdomain := string(body)
	token = lowhttp.GetHTTPPacketCookie(rsp.RawPacket, "PHPSESSID")

	if token == "" || subdomain == "" {
		return "", "", utils.Errorf("lowhttp.GetHTTPPacketCookie failed: %v", "cookie or subdomain is empty")
	}
	log.Infof("dnslog.cn subdomain: %s, token: %s", subdomain, token)
	return subdomain, token, nil
}

func (d *dnslogCNBroker) GetResult(token string, timeout time.Duration, proxy ...string) ([]*tpb.DNSLogEvent, error) {
	log.Infof("dnslog.cn token: %s", token)
	var r string
	var samples, _ = mutate.FuzzTagExec(`{{randint(10000, 99999)}}{{randint(10000, 99999)}}{{randint(10000, 99999)}}{{randint(1000, 9999)}}`)
	if len(samples) > 0 {
		r = samples[0]
	}

	packet := []byte(`GET /getrecords.php?t=0.38722448860909564 HTTP/1.1
Host: dnslog.cn
Accept: */*
Accept-Encoding: gzip, deflate
Accept-Language: zh-CN,zh;q=0.9
Cookie: PHPSESSID=aaa
Referer: http://dnslog.cn/
User-Agent: Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/114.0.0.0 Safari/537.36

`)
	packet = lowhttp.ReplaceHTTPPacketQueryParam(packet, "t", `0.`+r)
	packet = lowhttp.ReplaceHTTPPacketCookie(packet, "PHPSESSID", token)
	rspIns, err := lowhttp.HTTP(
		lowhttp.WithRequest(packet),
		lowhttp.WithTimeout(timeout),
		lowhttp.WithProxy(proxy...),
		lowhttp.WithDNSServers([]string{"1.1.1.1", "223.5.5.5"}),
	)
	if err != nil {
		log.Errorf("lowhttp.HTTP failed: %s", err)
		return nil, err
	}
	var i interface{}
	_, body := lowhttp.SplitHTTPPacketFast(rspIns.RawPacket)
	if len(body) > 0 {
		json.Unmarshal(body, &i)
	}
	if i == nil {
		return nil, nil
	}
	var events []*tpb.DNSLogEvent
	funk.ForEach(i, func(sub any) {
		params := utils.InterfaceToStringSlice(sub)
		if len(params) < 3 {
			return
		}
		var subdomain = params[0]
		if subdomain == "" {
			return
		}

		var ip = params[1]
		var timeStr = params[2]

		var event = &tpb.DNSLogEvent{
			Type:       "A",
			Token:      token,
			Domain:     subdomain,
			RemoteAddr: ip + ":0",
			RemoteIP:   ip,
			Raw:        []byte(spew.Sdump(sub)),
			Mode:       d.Name(),
		}

		if t, err := time.ParseInLocation(time.DateTime, timeStr, dnslogCNLocation); err == nil {
			event.Timestamp = t.Unix()
		}
		events = append(events, event)
	})
	return events, nil
}

const dnslogCNOffset = 8 * 60 * 60

var dnslogCNLocation = time.FixedZone("UTC+8", dnslogCNOffset)

// FixLegacyDNSLogCNTime corrects only remote records whose third field was parsed as UTC.
func FixLegacyDNSLogCNTime(e *tpb.DNSLogEvent) {
	if e.GetType() != "A" || (e.Mode != "" && e.Mode != defaultDNSLogCN.Name()) {
		return
	}
	if e.Mode == "" && !strings.HasSuffix(strings.TrimSuffix(e.Domain, "."), ".dnslog.cn") {
		return
	}
	lines := strings.SplitN(string(e.Raw), "\n", 5)
	if len(lines) < 4 || !strings.HasPrefix(lines[0], "([]interface {})") {
		return
	}
	s := time.Unix(e.Timestamp, 0).UTC().Format(time.DateTime)
	if strings.Contains(lines[3], `"`+s+`"`) {
		e.Timestamp -= dnslogCNOffset
	}
}

func (d *dnslogCNBroker) Name() string {
	return "dnslog.cn"
}

var defaultDNSLogCN = &dnslogCNBroker{}

func init() {
	register(defaultDNSLogCN)
}
