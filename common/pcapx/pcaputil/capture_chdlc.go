package pcaputil

import (
	"encoding/binary"
	"fmt"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
)

const ciscoHDLCHeaderLen = 4

var captureCiscoHDLCType = gopacket.RegisterLayerType(
	200002,
	gopacket.LayerTypeMetadata{Name: "CiscoHDLC", Decoder: captureCiscoHDLCDecoder{}},
)

// captureCiscoHDLC models the 4-byte Cisco HDLC framing header (Address,
// Control, 16-bit EtherType) for LINKTYPE_C_HDLC (104) captures.
type captureCiscoHDLC struct {
	Address  uint8
	Control  uint8
	Protocol layers.EthernetType
	contents []byte
	payload  []byte
}

func (*captureCiscoHDLC) LayerType() gopacket.LayerType { return captureCiscoHDLCType }
func (c *captureCiscoHDLC) LayerContents() []byte       { return c.contents }
func (c *captureCiscoHDLC) LayerPayload() []byte        { return c.payload }
func (*captureCiscoHDLC) LinkFlow() gopacket.Flow       { return gopacket.Flow{} }

type captureCiscoHDLCDecoder struct{}

func (captureCiscoHDLCDecoder) Decode(data []byte, b gopacket.PacketBuilder) error {
	if len(data) < ciscoHDLCHeaderLen {
		return fmt.Errorf("cisco hdlc header truncated: %d < %d", len(data), ciscoHDLCHeaderLen)
	}
	proto := layers.EthernetType(binary.BigEndian.Uint16(data[2:4]))
	layer := &captureCiscoHDLC{
		Address:  data[0],
		Control:  data[1],
		Protocol: proto,
		contents: data[:ciscoHDLCHeaderLen],
		payload:  data[ciscoHDLCHeaderLen:],
	}
	b.AddLayer(layer)
	b.SetLinkLayer(layer)
	return b.NextDecoder(proto)
}

