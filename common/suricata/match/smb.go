package match

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode/utf16"
)

const (
	smbMaxRecordBytes    = 2 << 20
	smbMaxBufferedPerDir = 2 << 20
	smbMaxFileBytes      = 256 << 10
	smbMaxHandles        = 32
)

// SMBFileTransfer represents a completed (or EOF-flushed) regular file
// payload carried over SMB1 or SMB2.
type SMBFileTransfer struct {
	Filename  string
	Data      []byte
	Direction int // 0 = client->server write, 1 = server->client read
}

type smbHandleState struct {
	filename string
	isPipe   bool
	data     []byte
	fileDir  int
	closed   bool
}

type smbPendingCreate struct {
	filename string
	isPipe   bool
}

type smbReadReq struct {
	handleKey string
}

// SMBStreamTracker performs bounded, per-flow stateful NBSS + SMB1/SMB2
// framing across both directions of a flow, extracting reassembled named-pipe
// streams for DCE/RPC and completed file payloads for file_data / filesize.
type SMBStreamTracker struct {
	rxBuf           [2][]byte
	nbssDisabled    [2]bool
	ipcTrees        map[uint32]bool
	pendingIPCTrees map[uint64]bool
	pendingCreates  map[uint64]smbPendingCreate
	pendingReads    map[uint64]smbReadReq
	handles         map[string]*smbHandleState
}

// NewSMBStreamTracker allocates a bounded SMB1/SMB2 session tracker.
func NewSMBStreamTracker() *SMBStreamTracker {
	return &SMBStreamTracker{
		ipcTrees:        make(map[uint32]bool, 4),
		pendingIPCTrees: make(map[uint64]bool, 4),
		pendingCreates:  make(map[uint64]smbPendingCreate, 8),
		pendingReads:    make(map[uint64]smbReadReq, 8),
		handles:         make(map[string]*smbHandleState, 8),
	}
}

// Consume appends new stream bytes for dir (0=to_server, 1=to_client) and
// returns newly extracted named-pipe chunks indexed by direction [2][]byte
// plus any regular files completed during this chunk.
func (s *SMBStreamTracker) Consume(dir int, delta []byte) (pipeChunks [2][]byte, completedFiles []SMBFileTransfer) {
	if s == nil || len(delta) == 0 || dir < 0 || dir > 1 || s.nbssDisabled[dir] {
		return pipeChunks, nil
	}
	if len(s.rxBuf[dir]) == 0 && delta[0] != 0x00 && delta[0] != 0x85 {
		s.nbssDisabled[dir] = true
		return pipeChunks, nil
	}
	if len(s.rxBuf[dir])+len(delta) > smbMaxBufferedPerDir {
		s.nbssDisabled[dir] = true
		s.rxBuf[dir] = nil
		return pipeChunks, nil
	}
	s.rxBuf[dir] = append(s.rxBuf[dir], delta...)

	buf := s.rxBuf[dir]
	if buf[0] == 0x00 {
		if len(buf) < 8 {
			return pipeChunks, nil
		}
		if !bytes.Equal(buf[4:8], []byte{0xff, 'S', 'M', 'B'}) &&
			!bytes.Equal(buf[4:8], []byte{0xfe, 'S', 'M', 'B'}) &&
			!bytes.Equal(buf[4:8], []byte{0xfd, 'S', 'M', 'B'}) {
			s.nbssDisabled[dir] = true
			s.rxBuf[dir] = nil
			return pipeChunks, nil
		}
	}
	pos := 0
	for pos+4 <= len(buf) {
		if buf[pos] != 0x00 {
			// Skip zero-length NBSS keepalive (0x85) if encountered.
			if buf[pos] == 0x85 {
				pos += 4
				continue
			}
			s.nbssDisabled[dir] = true
			s.rxBuf[dir] = nil
			return pipeChunks, completedFiles
		}
		nbLen := int(buf[pos+1])<<16 | int(buf[pos+2])<<8 | int(buf[pos+3])
		if nbLen == 0 || nbLen > smbMaxRecordBytes {
			s.nbssDisabled[dir] = true
			s.rxBuf[dir] = nil
			return pipeChunks, completedFiles
		}
		if pos+4+nbLen > len(buf) {
			break
		}
		record := buf[pos+4 : pos+4+nbLen]
		s.processRecord(dir, record, &pipeChunks, &completedFiles)
		pos += 4 + nbLen
	}
	if pos > 0 {
		rem := len(buf) - pos
		if rem > 0 {
			copy(buf[:rem], buf[pos:])
		}
		s.rxBuf[dir] = buf[:rem]
	}
	return pipeChunks, completedFiles
}

// FlushEOF emits any unclosed non-empty regular file transfers once at EOF.
func (s *SMBStreamTracker) FlushEOF() []SMBFileTransfer {
	if s == nil || len(s.handles) == 0 {
		return nil
	}
	var out []SMBFileTransfer
	for _, h := range s.handles {
		if h == nil || h.closed || h.isPipe || len(h.data) == 0 {
			continue
		}
		h.closed = true
		out = append(out, SMBFileTransfer{
			Filename:  h.filename,
			Data:      h.data,
			Direction: h.fileDir,
		})
		h.data = nil
	}
	return out
}

func (s *SMBStreamTracker) processRecord(dir int, rec []byte, pipeChunks *[2][]byte, files *[]SMBFileTransfer) {
	if len(rec) < 4 {
		return
	}
	if bytes.Equal(rec[:4], []byte{0xfe, 'S', 'M', 'B'}) {
		s.processSMB2Compound(dir, rec, pipeChunks, files)
		return
	}
	if bytes.Equal(rec[:4], []byte{0xff, 'S', 'M', 'B'}) {
		s.processSMB1(dir, rec, pipeChunks, files)
	}
}

func (s *SMBStreamTracker) processSMB2Compound(dir int, rec []byte, pipeChunks *[2][]byte, files *[]SMBFileTransfer) {
	off := 0
	for off+64 <= len(rec) {
		msg := rec[off:]
		if !bytes.Equal(msg[:4], []byte{0xfe, 'S', 'M', 'B'}) {
			break
		}
		nextCmd := int(binary.LittleEndian.Uint32(msg[20:24]))
		pdu := msg
		if nextCmd > 0 && nextCmd <= len(msg) {
			pdu = msg[:nextCmd]
		}
		s.processSMB2Message(dir, pdu, pipeChunks, files)
		if nextCmd <= 0 || off+nextCmd > len(rec) {
			break
		}
		off += nextCmd
	}
}

func (s *SMBStreamTracker) processSMB2Message(_ int, smb []byte, pipeChunks *[2][]byte, files *[]SMBFileTransfer) {
	if len(smb) < 64 {
		return
	}
	status := binary.LittleEndian.Uint32(smb[8:12])
	cmd := binary.LittleEndian.Uint16(smb[12:14])
	flags := binary.LittleEndian.Uint32(smb[16:20])
	isResp := flags&0x00000001 != 0
	msgID := binary.LittleEndian.Uint64(smb[24:32])
	treeID := binary.LittleEndian.Uint32(smb[36:40])

	switch cmd {
	case 0x0003: // TREE_CONNECT
		if !isResp && len(smb) >= 64+8 {
			pOff := int(binary.LittleEndian.Uint16(smb[64+4 : 64+6]))
			pLen := int(binary.LittleEndian.Uint16(smb[64+6 : 64+8]))
			if pOff >= 64 && pOff+pLen <= len(smb) {
				path := decodeUTF16LE(smb[pOff : pOff+pLen])
				if strings.HasSuffix(strings.ToUpper(path), `\IPC$`) || strings.EqualFold(path, "IPC$") {
					if len(s.pendingIPCTrees) < 64 {
						s.pendingIPCTrees[msgID] = true
					}
				}
			}
		} else if isResp && status == 0 {
			if s.pendingIPCTrees[msgID] {
				delete(s.pendingIPCTrees, msgID)
				if len(s.ipcTrees) < 64 {
					s.ipcTrees[treeID] = true
				}
			} else if len(smb) >= 64+2 && smb[64+2] == 0x02 { // SMB2_SHARE_TYPE_PIPE
				if len(s.ipcTrees) < 64 {
					s.ipcTrees[treeID] = true
				}
			}
		}
	case 0x0005: // CREATE
		if !isResp && len(smb) >= 64+48 {
			nOff := int(binary.LittleEndian.Uint16(smb[64+44 : 64+46]))
			nLen := int(binary.LittleEndian.Uint16(smb[64+46 : 64+48]))
			name := ""
			if nOff >= 64 && nOff+nLen <= len(smb) {
				name = decodeUTF16LE(smb[nOff : nOff+nLen])
			}
			isPipe := s.ipcTrees[treeID]
			if len(s.pendingCreates) < 64 {
				s.pendingCreates[msgID] = smbPendingCreate{filename: name, isPipe: isPipe}
			}
		} else if isResp && status == 0 && len(smb) >= 64+80 {
			pending := s.pendingCreates[msgID]
			delete(s.pendingCreates, msgID)
			key := "2:" + string(smb[64+64:64+80])
			s.openHandle(key, pending.filename, pending.isPipe)
		}
	case 0x0009: // WRITE
		if !isResp && len(smb) >= 64+32 {
			dOff := int(binary.LittleEndian.Uint16(smb[64+2 : 64+4]))
			dLen := int(binary.LittleEndian.Uint32(smb[64+4 : 64+8]))
			key := "2:" + string(smb[64+16:64+32])
			if dOff >= 64 && dLen > 0 && dOff+dLen <= len(smb) {
				payload := smb[dOff : dOff+dLen]
				s.appendHandleData(key, 0, payload, pipeChunks)
			}
		}
	case 0x0008: // READ
		if !isResp && len(smb) >= 64+32 {
			key := "2:" + string(smb[64+16:64+32])
			if len(s.pendingReads) < 64 {
				s.pendingReads[msgID] = smbReadReq{handleKey: key}
			}
		} else if isResp && status == 0 && len(smb) >= 64+8 {
			dOff := int(smb[64+2])
			dLen := int(binary.LittleEndian.Uint32(smb[64+4 : 64+8]))
			req, hasReq := s.pendingReads[msgID]
			delete(s.pendingReads, msgID)
			if dOff >= 64 && dLen > 0 && dOff+dLen <= len(smb) {
				payload := smb[dOff : dOff+dLen]
				if hasReq {
					s.appendHandleData(req.handleKey, 1, payload, pipeChunks)
				} else if s.ipcTrees[treeID] || (len(payload) >= 16 && payload[0] == 5 && (payload[1] == 0 || payload[1] == 1)) {
					pipeChunks[1] = append(pipeChunks[1], payload...)
				}
			}
		}
	case 0x000B: // IOCTL (FSCTL_PIPE_TRANSCEIVE)
		if !isResp && len(smb) >= 64+32 {
			ctl := binary.LittleEndian.Uint32(smb[64+4 : 64+8])
			if ctl == 0x0011c017 {
				inOff := int(binary.LittleEndian.Uint32(smb[64+24 : 64+28]))
				inLen := int(binary.LittleEndian.Uint32(smb[64+28 : 64+32]))
				if inOff >= 64 && inLen > 0 && inOff+inLen <= len(smb) {
					pipeChunks[0] = append(pipeChunks[0], smb[inOff:inOff+inLen]...)
				}
			}
		} else if isResp && status == 0 && len(smb) >= 64+40 {
			ctl := binary.LittleEndian.Uint32(smb[64+4 : 64+8])
			if ctl == 0x0011c017 {
				outOff := int(binary.LittleEndian.Uint32(smb[64+32 : 64+36]))
				outLen := int(binary.LittleEndian.Uint32(smb[64+36 : 64+40]))
				if outOff >= 64 && outLen > 0 && outOff+outLen <= len(smb) {
					pipeChunks[1] = append(pipeChunks[1], smb[outOff:outOff+outLen]...)
				}
			}
		}
	case 0x0006: // CLOSE
		if !isResp && len(smb) >= 64+24 {
			key := "2:" + string(smb[64+8:64+24])
			s.closeHandle(key, files)
		}
	}
}

func isSMB1AndXCommand(cmd byte) bool {
	switch cmd {
	case 0x24, 0x2d, 0x2e, 0x2f, 0x73, 0x74, 0x75, 0xa2:
		return true
	default:
		return false
	}
}

func (s *SMBStreamTracker) processSMB1(_ int, smb []byte, pipeChunks *[2][]byte, files *[]SMBFileTransfer) {
	if len(smb) < 35 {
		return
	}
	status := binary.LittleEndian.Uint32(smb[5:9])
	isResp := smb[9]&0x80 != 0
	unicode := binary.LittleEndian.Uint16(smb[10:12])&0x8000 != 0
	tid := uint32(binary.LittleEndian.Uint16(smb[24:26]))
	mid := uint64(binary.LittleEndian.Uint16(smb[30:32]))

	cmd := smb[4]
	wctPos := 32
	for step := 0; step < 8 && wctPos < len(smb); step++ {
		wct := int(smb[wctPos])
		paramsStart := wctPos + 1
		paramsEnd := paramsStart + wct*2
		if paramsEnd+2 > len(smb) {
			return
		}
		bcc := int(binary.LittleEndian.Uint16(smb[paramsEnd : paramsEnd+2]))
		dataStart := paramsEnd + 2
		dataEnd := min(len(smb), dataStart+bcc)
		dataBytes := smb[dataStart:dataEnd]

		switch cmd {
		case 0x75: // TREE_CONNECT_ANDX
			if !isResp && len(dataBytes) > 0 {
				// Pass bytes end with NUL + Path + Service
				upper := strings.ToUpper(decodeSMB1String(dataBytes, unicode))
				if strings.Contains(upper, `\IPC$`) || strings.Contains(upper, "IPC$") {
					s.pendingIPCTrees[mid] = true
				}
			} else if isResp && status == 0 {
				if s.pendingIPCTrees[mid] || strings.HasPrefix(string(dataBytes), "IPC") {
					delete(s.pendingIPCTrees, mid)
					s.ipcTrees[tid] = true
				}
			}
		case 0xa2: // NT_CREATE_ANDX
			if !isResp && wct >= 24 && len(dataBytes) > 0 {
				name := ""
				nameLen := int(binary.LittleEndian.Uint16(smb[paramsStart+5 : paramsStart+7]))
				if unicode && len(dataBytes) > 0 && len(dataBytes)%2 == 1 {
					// Align to 2-byte boundary if padding byte precedes UTF-16LE name.
					if dataBytes[0] == 0 || (len(dataBytes) >= 2 && dataBytes[1] == '\\' && dataBytes[2] == 0) {
						dataBytes = dataBytes[1:]
					}
				}
				if nameLen > 0 && nameLen <= len(dataBytes) {
					name = decodeSMB1String(dataBytes[:nameLen], unicode)
				} else {
					name = decodeSMB1String(dataBytes, unicode)
				}
				s.pendingCreates[mid] = smbPendingCreate{filename: strings.TrimRight(name, "\x00"), isPipe: s.ipcTrees[tid]}
			} else if isResp && status == 0 && wct >= 26 && paramsStart+7 <= paramsEnd {
				pending := s.pendingCreates[mid]
				delete(s.pendingCreates, mid)
				fid := binary.LittleEndian.Uint16(smb[paramsStart+5 : paramsStart+7])
				key := smb1HandleKey(fid)
				s.openHandle(key, pending.filename, pending.isPipe)
			}
		case 0x2d: // OPEN_ANDX
			if !isResp && len(dataBytes) > 0 {
				s.pendingCreates[mid] = smbPendingCreate{filename: strings.TrimRight(decodeSMB1String(dataBytes, unicode), "\x00"), isPipe: s.ipcTrees[tid]}
			} else if isResp && status == 0 && wct >= 15 && paramsStart+6 <= paramsEnd {
				pending := s.pendingCreates[mid]
				delete(s.pendingCreates, mid)
				fid := binary.LittleEndian.Uint16(smb[paramsStart+4 : paramsStart+6])
				s.openHandle(smb1HandleKey(fid), pending.filename, pending.isPipe)
			}
		case 0x2f: // WRITE_ANDX
			if !isResp && wct >= 12 && paramsStart+24 <= paramsEnd {
				fid := binary.LittleEndian.Uint16(smb[paramsStart+4 : paramsStart+6])
				dLen := int(binary.LittleEndian.Uint16(smb[paramsStart+20 : paramsStart+22]))
				dOff := int(binary.LittleEndian.Uint16(smb[paramsStart+22 : paramsStart+24]))
				if dOff >= 32 && dLen > 0 && dOff+dLen <= len(smb) {
					s.appendHandleData(smb1HandleKey(fid), 0, smb[dOff:dOff+dLen], pipeChunks)
				}
			}
		case 0x2e: // READ_ANDX
			if !isResp && wct >= 10 && paramsStart+6 <= paramsEnd {
				fid := binary.LittleEndian.Uint16(smb[paramsStart+4 : paramsStart+6])
				s.pendingReads[mid] = smbReadReq{handleKey: smb1HandleKey(fid)}
			} else if isResp && status == 0 && wct >= 12 && paramsStart+14 <= paramsEnd {
				dLen := int(binary.LittleEndian.Uint16(smb[paramsStart+10 : paramsStart+12]))
				dOff := int(binary.LittleEndian.Uint16(smb[paramsStart+12 : paramsStart+14]))
				req, hasReq := s.pendingReads[mid]
				delete(s.pendingReads, mid)
				if dOff >= 32 && dLen > 0 && dOff+dLen <= len(smb) {
					payload := smb[dOff : dOff+dLen]
					if hasReq {
						s.appendHandleData(req.handleKey, 1, payload, pipeChunks)
					} else if s.ipcTrees[tid] || (len(payload) >= 16 && payload[0] == 5 && (payload[1] == 0 || payload[1] == 1)) {
						pipeChunks[1] = append(pipeChunks[1], payload...)
					}
				}
			}
		case 0x25: // SMB_COM_TRANSACTION (named pipe \PIPE\ ...)
			if !isResp && wct >= 14 && paramsStart+24 <= paramsEnd {
				dCount := int(binary.LittleEndian.Uint16(smb[paramsStart+20 : paramsStart+22]))
				dOff := int(binary.LittleEndian.Uint16(smb[paramsStart+22 : paramsStart+24]))
				if dOff >= 32 && dCount > 0 && dOff+dCount <= len(smb) {
					pipeChunks[0] = append(pipeChunks[0], smb[dOff:dOff+dCount]...)
				}
			} else if isResp && status == 0 && wct >= 10 && paramsStart+14 <= paramsEnd {
				dCount := int(binary.LittleEndian.Uint16(smb[paramsStart+10 : paramsStart+12]))
				dOff := int(binary.LittleEndian.Uint16(smb[paramsStart+12 : paramsStart+14]))
				if dOff >= 32 && dCount > 0 && dOff+dCount <= len(smb) {
					pipeChunks[1] = append(pipeChunks[1], smb[dOff:dOff+dCount]...)
				}
			}
		case 0x04: // CLOSE
			if !isResp && wct >= 3 && paramsStart+2 <= paramsEnd {
				fid := binary.LittleEndian.Uint16(smb[paramsStart : paramsStart+2])
				s.closeHandle(smb1HandleKey(fid), files)
			}
		}

		if !isSMB1AndXCommand(cmd) || wct < 2 || paramsStart+4 > paramsEnd {
			break
		}
		nextCmd := smb[paramsStart]
		nextOff := int(binary.LittleEndian.Uint16(smb[paramsStart+2 : paramsStart+4]))
		if nextCmd == 0xff || nextOff <= wctPos || nextOff >= len(smb) {
			break
		}
		cmd = nextCmd
		wctPos = nextOff
	}
}

func smb1HandleKey(fid uint16) string {
	var b [4]byte
	b[0] = '1'
	b[1] = ':'
	binary.LittleEndian.PutUint16(b[2:], fid)
	return string(b[:])
}

func (s *SMBStreamTracker) openHandle(key, filename string, isPipe bool) {
	if len(s.handles) >= smbMaxHandles {
		for k, h := range s.handles {
			if h.closed {
				delete(s.handles, k)
			}
		}
		if len(s.handles) >= smbMaxHandles {
			return
		}
	}
	upperName := strings.ToUpper(filename)
	if strings.Contains(upperName, `\PIPE\`) || strings.HasPrefix(upperName, "PIPE\\") {
		isPipe = true
	}
	s.handles[key] = &smbHandleState{
		filename: filename,
		isPipe:   isPipe,
	}
}

func (s *SMBStreamTracker) appendHandleData(key string, dir int, payload []byte, pipeChunks *[2][]byte) {
	h := s.handles[key]
	if h == nil {
		if len(payload) >= 16 && payload[0] == 5 && (payload[1] == 0 || payload[1] == 1) {
			pipeChunks[dir] = append(pipeChunks[dir], payload...)
		}
		return
	}
	if h.isPipe {
		pipeChunks[dir] = append(pipeChunks[dir], payload...)
		return
	}
	h.fileDir = dir
	if len(h.data) < smbMaxFileBytes {
		take := min(len(payload), smbMaxFileBytes-len(h.data))
		h.data = append(h.data, payload[:take]...)
	}
}

func (s *SMBStreamTracker) closeHandle(key string, files *[]SMBFileTransfer) {
	h := s.handles[key]
	if h == nil || h.closed {
		return
	}
	h.closed = true
	if !h.isPipe && len(h.data) > 0 {
		*files = append(*files, SMBFileTransfer{
			Filename:  h.filename,
			Data:      h.data,
			Direction: h.fileDir,
		})
	}
	h.data = nil
	delete(s.handles, key)
}

func decodeUTF16LE(raw []byte) string {
	n := len(raw) / 2
	if n == 0 {
		return ""
	}
	u16 := make([]uint16, 0, n)
	for i := 0; i+1 < len(raw); i += 2 {
		v := binary.LittleEndian.Uint16(raw[i : i+2])
		if v == 0 {
			break
		}
		u16 = append(u16, v)
	}
	return string(utf16.Decode(u16))
}

func decodeSMB1String(raw []byte, unicode bool) string {
	if unicode {
		if s := decodeUTF16LE(raw); s != "" {
			return s
		}
	}
	if end := bytes.IndexByte(raw, 0); end >= 0 {
		return string(raw[:end])
	}
	return string(raw)
}
