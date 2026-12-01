package match

import (
	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
)

// ExtractDNSQueryName extracts the primary DNS query name, raw DNS layer bytes,
// QR response flag, and presence flag from a decoded packet.
func ExtractDNSQueryName(pk gopacket.Packet) (queryName []byte, rawDNS []byte, isResponse bool, ok bool) {
	dns := dnsLayer(pk)
	if dns == nil {
		return nil, nil, false, false
	}
	if len(dns.Questions) > 0 {
		queryName = dns.Questions[0].Name
	}
	return queryName, dns.LayerContents(), dns.QR, true
}

func dnsLayer(pk gopacket.Packet) *layers.DNS {
	if pk == nil {
		return nil
	}
	dns, _ := pk.Layer(layers.LayerTypeDNS).(*layers.DNS)
	return dns
}

func dnsParser(c *matchContext) error {
	dns := dnsLayer(c.PK)
	if !c.Must(dns != nil) {
		return nil
	}
	c.dns = dns
	c.SetBufferProvider(func(mdf modifier.Modifier) []byte {
		if mdf == modifier.Default {
			return dns.LayerContents()
		}
		return nil
	})

	return nil
}

func dnsMatcher(c *matchContext) error {
	if !c.Must(c.Rule.ContentRuleConfig != nil) {
		return nil
	}

	dns := c.dns
	config := c.Rule.ContentRuleConfig.DNS
	if config == nil {
		return nil
	}
	if config.OpcodeSet && !c.Must(negIf(config.OpcodeNegative, int(dns.OpCode) == config.Opcode)) {
		return nil
	}
	if config.RCode != nil && !c.Must(config.RCode.Match(int(dns.ResponseCode))) {
		return nil
	}
	if config.RRType != nil {
		matched := false
		for _, question := range dns.Questions {
			matched = matched || config.RRType.Match(int(question.Type))
		}
		for _, records := range [][]layers.DNSResourceRecord{dns.Answers, dns.Authorities, dns.Additionals} {
			for _, record := range records {
				matched = matched || config.RRType.Match(int(record.Type))
			}
		}
		if !c.Must(matched) {
			return nil
		}
	}
	return nil
}
