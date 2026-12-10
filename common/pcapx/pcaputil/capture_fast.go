package pcaputil

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
)

// gopacket declares LINKTYPE_IPV4/IPV6 but does not register their decoders.
// Select the explicit network decoder locally, preserving the recorded link
// type and avoiding process-wide changes to the dependency's metadata table.
func captureLinkDecoder(link layers.LinkType) gopacket.Decoder {
	switch link {
	case layers.LinkTypeEthernet, layers.LinkTypeLinuxSLL, layers.LinkTypeLinuxSLL2, layers.LinkTypeRaw, layers.LinkTypeNull, layers.LinkTypeLoop:
		return captureCarrierDecoder{inner: link}
	case layers.LinkType(274): // LINKTYPE_ETHERNET_MPACKET
		return captureMPacketDecoder{}
	case layers.LinkType(192): // LINKTYPE_PPI, selected version0 Ethernet profile
		return capturePPIDecoder{}
	case layers.LinkType(104): // LINKTYPE_C_HDLC
		return captureCarrierDecoder{inner: captureCiscoHDLCDecoder{}}
	case layers.LinkType(227): // LINKTYPE_CAN_SOCKETCAN
		return socketCANDecoder{}
	case layers.LinkTypeIPv4:
		return captureCarrierDecoder{inner: layers.LayerTypeIPv4}
	case layers.LinkTypeIPv6:
		return captureCarrierDecoder{inner: layers.LayerTypeIPv6}
	default:
		return link
	}
}

func (c *CaptureConfig) emitUDPDatagramFromPacket(packet gopacket.Packet) {
	var srcIP, dstIP string
	var udp *layers.UDP
	for _, layer := range packet.Layers() {
		if network, ok := layer.(gopacket.NetworkLayer); ok {
			srcIP, dstIP = network.NetworkFlow().Src().String(), network.NetworkFlow().Dst().String()
		}
		switch transport := layer.(type) {
		case *layers.UDP:
			udp = transport
		case *layers.TCP:
			udp = nil
		}
	}
	if udp == nil || srcIP == "" {
		return
	}
	refs := CapturePacketReferences(packet)
	if len(refs) == 0 {
		return
	}
	obs := UDPDatagramObservation{
		Refs:            refs,
		SourceIP:        srcIP,
		DestinationIP:   dstIP,
		SourcePort:      uint16(udp.SrcPort),
		DestinationPort: uint16(udp.DstPort),
		Length:          udp.Length,
		Payload:         udp.Payload,
		Truncated:       packet.Metadata().Truncated,
		Timestamp:       packet.Metadata().Timestamp,
	}
	for _, h := range c.onUDPDatagram {
		h(obs)
	}
}

// offlineDecoder reuses layer structs only when no caller can observe a packet.
// TrafficPool copies every byte that outlives Feed. Unusual encapsulations keep
// using gopacket's complete decoder (VLAN, tunnels and IPv6 extensions).
type offlineDecoder struct {
	conf      *CaptureConfig
	link      layers.LinkType
	ethernet  layers.Ethernet
	loopback  layers.Loopback
	ipv4      layers.IPv4
	ipv6      layers.IPv6
	tcp       layers.TCP
	udp       layers.UDP
	truncated bool
}

func (d *offlineDecoder) SetTruncated() { d.truncated = true }

func (d *offlineDecoder) feed(ctx context.Context, raw []byte, ci gopacket.CaptureInfo) bool {
	return d.feedWithEvidence(ctx, raw, ci, evidenceFrom(ci))
}

// The internal TCP path carries evidence by value; only observable packet
// metadata materializes an owned AncillaryData slice.
func (d *offlineDecoder) feedWithEvidence(ctx context.Context, raw []byte, ci gopacket.CaptureInfo, evidence captureEvidence) (decoded bool) {
	feeding := false
	d.truncated = false
	// Match packetHandler's callback isolation on the regular packet path.
	defer func() {
		if err := recover(); err != nil {
			if !feeding {
				d.conf.trafficPool.malformedPacket(fmt.Sprintf("malformed packet decoder panic: %v", err))
			} else {
				decoded = true // accounted separately as a callback panic
				d.conf.trafficPool.notePanic(err)
				log.Errorf("TCP assembly callback panic: %v", err)
				utils.PrintCurrentGoroutineRuntimeStack()
			}
		}
	}()
	if d.conf.DisableAssembly {
		return true
	}
	if d.link == 227 && len(raw) == 0 && d.conf.binParser != nil {
		d.conf.binParser.decodeCANRecord(raw, evidence, ci)
		return false
	}
	fallback := func() bool {
		packet := gopacket.NewPacket(raw, captureLinkDecoder(d.link), gopacket.DecodeOptions{Lazy: true, NoCopy: true, DecodeStreamsAsDatagrams: d.conf.binParser == nil})
		packet.Metadata().CaptureInfo = withEvidence(ci, evidence)
		feeding = true
		d.conf.packetHandler(ctx, packet)
		_, tcp := packet.TransportLayer().(*layers.TCP)
		return tcp
	}
	var network gopacket.SerializableLayer
	var ethernet *layers.Ethernet
	ipBytes := raw
	var next gopacket.LayerType
	switch d.link {
	case layers.LinkTypeEthernet:
		if err := d.ethernet.DecodeFromBytes(raw, d); err != nil {
			d.conf.trafficPool.malformedPacket(err.Error())
			return
		}
		ethernet, ipBytes, next = &d.ethernet, d.ethernet.Payload, d.ethernet.NextLayerType()
	case layers.LinkTypeLinuxSLL:
		if len(raw) >= 16 {
			et := layers.EthernetType(binary.BigEndian.Uint16(raw[14:16]))
			if et == layers.EthernetTypeIPv4 || et == layers.EthernetTypeIPv6 {
				ipBytes, next = raw[16:], et.LayerType()
			}
		}
	case layers.LinkTypeLinuxSLL2:
		if len(raw) >= 20 {
			et := layers.EthernetType(binary.BigEndian.Uint16(raw[0:2]))
			if et == layers.EthernetTypeIPv4 || et == layers.EthernetTypeIPv6 {
				ipBytes, next = raw[20:], et.LayerType()
			}
		}
	case layers.LinkTypeNull, layers.LinkTypeLoop:
		if err := d.loopback.DecodeFromBytes(raw, d); err != nil {
			d.conf.trafficPool.malformedPacket(err.Error())
			return
		}
		ipBytes, next = d.loopback.Payload, d.loopback.NextLayerType()
	case layers.LinkTypeIPv4:
		next = layers.LayerTypeIPv4
	case layers.LinkTypeIPv6:
		next = layers.LayerTypeIPv6
	case layers.LinkTypeRaw:
		if len(raw) > 0 {
			if raw[0]>>4 == 4 {
				next = layers.LayerTypeIPv4
			} else if raw[0]>>4 == 6 {
				next = layers.LayerTypeIPv6
			}
		}
	case layers.LinkType(104):
		if len(raw) >= ciscoHDLCHeaderLen {
			ipBytes = raw[ciscoHDLCHeaderLen:]
			next = layers.EthernetType(binary.BigEndian.Uint16(raw[2:4])).LayerType()
		}
	}
	var transport layers.IPProtocol
	switch next {
	case layers.LayerTypeIPv4:
		err := decodeProtocolIPv4(&d.ipv4, ipBytes, d)
		if err != nil {
			return fallback()
		}
		if d.ipv4.Version != 4 || d.truncated {
			return fallback()
		}
		if d.ipv4.FragOffset == 0 && d.ipv4.Flags&layers.IPv4MoreFragments == 0 {
			network = &d.ipv4
			transport = d.ipv4.Protocol
		}
	case layers.LayerTypeIPv6:
		err := decodeProtocolIPv6(&d.ipv6, ipBytes, d)
		if err != nil {
			return fallback()
		}
		if d.ipv6.Version != 6 || d.truncated {
			return fallback()
		}
		network, transport = &d.ipv6, d.ipv6.NextHeader
		if d.ipv6.HopByHop != nil {
			transport = d.ipv6.HopByHop.NextHeader
		}
	}
	if network != nil && transport == layers.IPProtocolTCP {
		if err := d.tcp.DecodeFromBytes(network.(gopacket.NetworkLayer).LayerPayload(), d); err != nil {
			d.conf.trafficPool.malformedPacket(err.Error())
			return
		}
		feeding = true
		d.conf.trafficPool.feedEvidence(ethernet, network, &d.tcp, evidence, ci.Timestamp)
		return true
	}
	if network != nil && transport == layers.IPProtocolUDP && (d.conf.binParser != nil || len(d.conf.onUDPDatagram) > 0) {
		if err := d.udp.DecodeFromBytes(network.(gopacket.NetworkLayer).LayerPayload(), d); err == nil {
			selected := d.conf.binParser != nil && (d.conf.binParser.datagramDecodeAs[uint16(d.udp.DstPort)] != "" || d.conf.binParser.datagramDecodeAs[uint16(d.udp.SrcPort)] != "")
			gpe := d.udp.DstPort == 4790 && d.udp.DstPort.LayerType() == gopacket.LayerTypePayload && observedVXLANGPE(d.udp.LayerPayload())
			if !selected && (udpEncapsulation(d.udp.NextLayerType()) || gpe) {
				return fallback()
			}
			if d.conf.binParser != nil && d.conf.binParser.l2tp3UDPNeedsPacket(network.(gopacket.NetworkLayer), &d.udp, evidence.Ref.Domain) {
				return fallback()
			}
			feeding = true
			if len(d.conf.onUDPDatagram) > 0 {
				refs := evidence.refs
				if len(refs) == 0 && evidence.Ref.Number != 0 {
					refs = []PacketReference{evidence.Ref}
				}
				if len(refs) > 0 {
					nl := network.(gopacket.NetworkLayer)
					obs := UDPDatagramObservation{
						Refs:            refs,
						SourceIP:        nl.NetworkFlow().Src().String(),
						DestinationIP:   nl.NetworkFlow().Dst().String(),
						SourcePort:      uint16(d.udp.SrcPort),
						DestinationPort: uint16(d.udp.DstPort),
						Length:          d.udp.Length,
						Payload:         d.udp.Payload,
						Truncated:       d.truncated,
						Timestamp:       ci.Timestamp,
					}
					for _, h := range d.conf.onUDPDatagram {
						h(obs)
					}
				}
			}
			if d.conf.binParser != nil {
				if !d.conf.binParser.config.DisableCrossTransportSync {
					d.conf.trafficPool.synchronizeProtocolContext()
				}
				d.conf.binParser.datagramFields(network.(gopacket.NetworkLayer), &d.udp, withEvidence(ci, evidence), d.truncated)
			}
			return false
		}
		// A partial UDP layer can still produce an incomplete event through
		// the original packet path. Preserve its behavior for decoder errors.
	}
	return fallback()
}

func openOfflineFast(conf *CaptureConfig, ctx context.Context, handler *PcapHandleWrapper) error {
	d := offlineDecoder{conf: conf, link: handler.LinkType()}
	read := handler.handle.ZeroCopyReadPacketData
	// Classic pcap needs no native protocol processing. Amortize file reads in
	// Go and avoid a cgo transition per packet. Keep libpcap for pcapng, unusual
	// headers and callers that can configure the exposed native handle.
	if conf.onNetInterfaceCreated == nil && conf.BPFFilter == "" {
		if file, err := os.Open(conf.Filename); err == nil {
			defer file.Close()
			if reader, err := newClassicPcapReader(file); err == nil {
				// Older native backends expose only microsecond precision. Keep
				// their timestamp semantics when reading a nanosecond file.
				if reader.scale != 1 || handler.handle.Resolution() == gopacket.TimestampResolutionNanosecond {
					d.link = reader.link
					read = reader.read
				}
			}
		}
	}
	var number uint64
	for ctx.Err() == nil {
		// Consume the borrowed Go/native buffer before the next read invalidates it.
		raw, ci, err := read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		number++
		evidence := captureEvidence{Ref: PacketReference{Number: number, Domain: CaptureDomain{Interface: ci.InterfaceIndex}}}
		conf.trafficPool.observeCaptureInfo(len(raw), ci)
		if conf.recorder != nil {
			if err := conf.recorder.write(raw, ci, d.link); err != nil {
				return err
			}
		}
		if conf.trafficPool.parallel != nil && conf.trafficPool.owner == nil && !conf.DisableAssembly {
			if key, ok, err := rawFlowKey(raw, d.link); err != nil {
				if conf.binParser != nil || conf.transportNormalizer != nil {
					d.feedWithEvidence(ctx, raw, ci, evidence)
				} else {
					conf.trafficPool.malformedPacket(err.Error())
				}
			} else if ok {
				conf.trafficPool.parallel.submit(workerPacket{data: raw, ts: ci.Timestamp, captureLength: ci.CaptureLength, originalLength: ci.Length, link: d.link, raw: true, key: key, evidence: evidence})
			} else if conf.binParser != nil || conf.transportNormalizer != nil {
				d.feedWithEvidence(ctx, raw, ci, evidence)
			}
		} else {
			d.feedWithEvidence(ctx, raw, ci, evidence)
		}
	}
	return nil
}
