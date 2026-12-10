package pcaputil

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"
)

// classicPcapReader borrows packet bytes directly from a bounded read buffer.
// The caller must consume each packet before the next read. Large records use
// one reusable, bounded overflow buffer; malformed lengths never drive an
// unbounded allocation. Other formats remain on the native libpcap path.
type classicPcapReader struct {
	input                   *bufio.Reader
	order                   binary.ByteOrder
	scale                   int64
	snaplen                 uint32
	link                    layers.LinkType
	large                   []byte
	normalizeOriginalLength bool
}

func newClassicPcapReader(input io.Reader) (*classicPcapReader, error) {
	r := &classicPcapReader{input: bufio.NewReaderSize(input, 256<<10), scale: 1000}
	header, err := r.input.Peek(24)
	if err != nil {
		return nil, err
	}
	switch binary.LittleEndian.Uint32(header[:4]) {
	case 0xa1b2c3d4:
		r.order = binary.LittleEndian
	case 0xd4c3b2a1:
		r.order = binary.BigEndian
	case 0xa1b23c4d:
		r.order, r.scale = binary.LittleEndian, 1
	case 0x4d3cb2a1:
		r.order, r.scale = binary.BigEndian, 1
	default:
		return nil, fmt.Errorf("not a classic pcap")
	}
	// Extended link flags (for example FCS metadata) retain native handling.
	if r.order.Uint32(header[20:24]) > 0xffff {
		return nil, fmt.Errorf("extended pcap link metadata requires native reader")
	}
	// Reuse the established global-header validation (version and link type).
	validated, err := pcapgo.NewReader(r.input)
	if err != nil {
		return nil, err
	}
	r.snaplen, r.link = validated.Snaplen(), validated.LinkType()
	if r.snaplen == 0 || r.snaplen > 16<<20 {
		return nil, fmt.Errorf("pcap snapshot length requires native reader")
	}
	return r, nil
}

func (r *classicPcapReader) read() ([]byte, gopacket.CaptureInfo, error) {
	var ci gopacket.CaptureInfo
	header, err := r.input.Peek(16)
	if err != nil {
		if err == io.EOF && len(header) != 0 {
			err = io.ErrUnexpectedEOF
		}
		return nil, ci, err
	}
	ci.Timestamp = time.Unix(int64(r.order.Uint32(header[:4])), int64(r.order.Uint32(header[4:8]))*r.scale)
	captured, length := r.order.Uint32(header[8:12]), r.order.Uint32(header[12:16])
	ci.CaptureLength, ci.Length = int(captured), int(length)
	if captured > r.snaplen || (captured > length && !r.normalizeOriginalLength) {
		return nil, ci, fmt.Errorf("invalid pcap record length: captured=%d wire=%d snaplen=%d", captured, length, r.snaplen)
	}
	if captured > length {
		ci.Length = int(captured)
		ci.AncillaryData = []interface{}{PcapOriginalLength(length)}
	}
	r.input.Discard(16)
	var raw []byte
	if int(captured) <= r.input.Size() {
		raw, err = r.input.Peek(int(captured))
		if err == nil {
			r.input.Discard(int(captured))
		}
	} else {
		if cap(r.large) < int(captured) {
			r.large = make([]byte, captured)
		}
		raw = r.large[:captured]
		_, err = io.ReadFull(r.input, raw)
	}
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return raw, ci, err
}

// PcapReaderOptions controls explicit offline capture metadata policies.
// It never relaxes captured-byte, snapshot, allocation or protocol bounds.
type PcapReaderOptions struct {
	// NormalizeLegacyOriginalLength repairs legacy record metadata when the
	// original length is smaller than the captured length. The original value
	// is retained as PcapOriginalLength in CaptureInfo.AncillaryData. Default
	// readers remain strict. PCAP draft-ietf-opsawg-pcap-09 section 5 permits
	// this conversion; it is not proof of valid on-wire packet contents.
	NormalizeLegacyOriginalLength bool
	// IgnoreEmbeddedSecrets validates and discards PCAPNG Decryption Secrets
	// Blocks. It never loads or authorizes their contents. Supply authorized
	// keys separately with WithTLSSecrets. The default rejects these blocks.
	IgnoreEmbeddedSecrets bool
}

// PcapOriginalLength is the unmodified record-header value before an explicitly
// requested normalization. Its value owns no mutable data.
type PcapOriginalLength uint32

// NewBoundedPcapReaderWithOptions returns a bounded classic PCAP reader with
// explicit metadata policy; unsupported formats are still rejected.
func NewBoundedPcapReaderWithOptions(input io.Reader, opts PcapReaderOptions) (*classicPcapReader, error) {
	r, err := newClassicPcapReader(input)
	if err == nil {
		r.normalizeOriginalLength = opts.NormalizeLegacyOriginalLength
	}
	return r, err
}

// NewBoundedPcapReader shares ReplayPcap's pre-allocation validation with
// offline consumers. ReadPacketData returns owned bytes, like pcapgo.Reader.
func NewBoundedPcapReader(input io.Reader) (*classicPcapReader, error) {
	return newClassicPcapReader(input)
}
func (r *classicPcapReader) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	raw, ci, err := r.read()
	if err != nil {
		return nil, ci, err
	}
	return append([]byte(nil), raw...), ci, nil
}

// ReadPacketWithHeader reads one classic PCAP record and returns its exact
// 16-byte record header alongside the owned packet bytes, avoiding a second
// file read per packet when persisting lossless capture framing.
func (r *classicPcapReader) ReadPacketWithHeader() ([16]byte, []byte, gopacket.CaptureInfo, error) {
	var hdr [16]byte
	if peeked, err := r.input.Peek(16); err == nil {
		copy(hdr[:], peeked)
	}
	raw, ci, err := r.read()
	if err != nil {
		return hdr, nil, ci, err
	}
	return hdr, append([]byte(nil), raw...), ci, nil
}
func (r *classicPcapReader) LinkType() layers.LinkType { return r.link }
func (r *classicPcapReader) Snaplen() uint32           { return r.snaplen }
