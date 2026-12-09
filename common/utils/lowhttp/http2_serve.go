package lowhttp

import (
	"bytes"
	"context"
	"errors"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bufpipe"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type h2RequestState struct {
	config *http2ConnectionConfig
	ctx    context.Context
	cancel context.CancelFunc

	streamId       int
	headerHPackBuf *bytes.Buffer
	bodyReader     *bufpipe.PipeReader
	bodyBuf        *bufpipe.PipeWriter
	headerEnd      bool
	onDone         func()
}

func (w *h2RequestState) headerDone(req *http.Request, pairs []*ypb.KVPair) error {
	if w.headerEnd {
		return nil
	}
	w.headerEnd = true
	go func() {
		defer func() {
			_ = w.Close()
			if w.onDone != nil {
				w.onDone()
			}
			if err := recover(); err != nil {
				log.Errorf("emitRequest panic, h2 stream(%v) header done failed: %s", w.streamId, err)
			}
		}()
		err := w.emitRequestHeader(req, pairs)
		if err != nil {
			log.Errorf("h2 stream(%v) header failed: %s", w.streamId, err)
			_ = w.Close()
		}
	}()
	return nil
}

func (w *h2RequestState) Close() error {
	w.cancel()
	w.bodyReader.Close()
	w.bodyBuf.Close()
	return nil
	// return w.config.frame.WriteRSTStream(uint32(w.streamId), http2.ErrCodeStreamClosed)
}

func newH2RequestState(
	streamId int, config *http2ConnectionConfig,
) *h2RequestState {
	r, w := utils.NewBufPipe(nil)
	ctx, cancel := context.WithCancel(context.Background())
	return &h2RequestState{
		config:         config,
		ctx:            ctx,
		cancel:         cancel,
		streamId:       int(streamId),
		headerHPackBuf: new(bytes.Buffer),
		bodyReader:     r,
		bodyBuf:        w,
	}
}

func (w *h2RequestState) emitRequestHeader(req *http.Request, pairs []*ypb.KVPair) error {
	defer w.cancel()
	var buf = new(bytes.Buffer)
	if req == nil {
		return utils.Error("h2 server request is nil")
	}
	buf.WriteString(req.Method)
	buf.WriteByte(' ')
	buf.WriteString(req.RequestURI)
	// Keep the "HTTP/2" marker here: the parsed request carries it for display
	// fidelity (the UI shows the client-facing protocol). The upstream wire
	// protocol is NOT decided by this marker — minimartian.execLowhttp picks
	// it from the origin h2 cache and rewrites the wire copy when using h1.
	buf.WriteString(" HTTP/2\r\n")
	buf.WriteString("Host: ")
	buf.WriteString(req.Host)
	for _, p := range pairs {
		buf.WriteString("\r\n")
		buf.WriteString(p.Key)
		buf.WriteString(": ")
		buf.WriteString(p.Value)
	}
	buf.WriteString("\r\n\r\n")
	err := w.config.handleRequest(w, buf.Bytes(), w.bodyReader)
	if err != nil && err != io.EOF {
		if w.ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			w.config.frWriteMutex.Lock()
			_ = w.config.frame.WriteRSTStream(uint32(w.streamId), http2.ErrCodeCancel)
			w.config.frWriteMutex.Unlock()
			return nil
		}
		log.Errorf("emitRequestHeader failed: %v", err)
		if err := w.config.close(); err != nil {
			log.Errorf("close h2 conn fail:%v", err)
		}
	}
	return nil
}

func serveH2(r io.Reader, conn net.Conn, opt ...h2Option) error {
	var config = &http2ConnectionConfig{
		handler: func(context.Context, []byte, io.ReadCloser) ([]byte, io.ReadCloser, error) {
			return nil, nil, utils.Errorf("h2 config is nil")
		},
	}
	for _, o := range opt {
		o(config)
	}

	// handshake
	// 1. read preface
	var preface = make([]byte, len(http2.ClientPreface))
	if config.timeouts.Preface > 0 {
		_ = conn.SetReadDeadline(time.Now().Add(config.timeouts.Preface))
	}
	n, err := io.ReadAtLeast(r, preface, len(preface))
	if config.timeouts.Preface > 0 {
		_ = conn.SetReadDeadline(time.Time{})
	}
	if err != nil {
		return utils.Errorf("h2 server read preface error: %v", err)
	}
	if n != len(preface) {
		return utils.Errorf("h2 server read preface error: read %d bytes, expected %d bytes", n, len(preface))
	}

	frame := http2.NewFramer(conn, r)
	frWriteMutex := new(sync.Mutex)
	config.frame = frame
	config.conn = conn
	config.frWriteMutex = frWriteMutex
	// send settings
	/*
		{SettingMaxFrameSize, sc.srv.maxReadFrameSize()},
		{SettingMaxConcurrentStreams, sc.advMaxStreams},
		{SettingMaxHeaderListSize, sc.maxHeaderListSize()},
		{SettingInitialWindowSize, uint32(sc.srv.initialStreamRecvWindowSize())},
	*/
	// init window
	config.connWindowControl = newControl(65535)
	config.peerInitialWindowSize = 65535

	frWriteMutex.Lock()
	err = frame.WriteSettings(
		http2.Setting{ID: http2.SettingInitialWindowSize, Val: defaultStreamReceiveWindowSize},
		http2.Setting{ID: http2.SettingMaxFrameSize, Val: defaultMaxFrameSize},
		http2.Setting{ID: http2.SettingMaxConcurrentStreams, Val: defaultMaxConcurrentStreamSize},
		http2.Setting{ID: http2.SettingMaxHeaderListSize, Val: defaultMaxHeaderListSize},
	)
	if err != nil {
		frWriteMutex.Unlock()
		return utils.Errorf("h2 server write settings error: %v", err)
	}
	connWindowIncrease := defaultStreamReceiveWindowSize - 65535
	if connWindowIncrease > 0 {
		err = frame.WriteWindowUpdate(0, uint32(connWindowIncrease))
	}
	frWriteMutex.Unlock()
	if err != nil {
		return utils.Errorf("h2 server write connection window update error: %v", err)
	}

	var (
		hdec = hpack.NewDecoder(defaultHeaderTableSize, nil)

		// hpack encoder
		hencMutex = new(sync.Mutex)
		hencBuf   = new(bytes.Buffer)
		henc      = hpack.NewEncoder(hencBuf)
	)

	config.henc = henc
	config.hencBuf = hencBuf
	config.hencMutex = hencMutex

	// read settings
	streamToBuf := new(sync.Map)
	var activeStreams atomic.Int32
	var draining atomic.Bool
	defer streamToBuf.Range(func(_, value any) bool {
		if req, ok := value.(*h2RequestState); ok {
			_ = req.Close()
		}
		return true
	})
	getReq := func(streamIdU21 uint32) *h2RequestState {
		streamId := int(streamIdU21)
		var req *h2RequestState
		raw, ok := streamToBuf.Load(streamId)
		if !ok {
			req = newH2RequestState(streamId, config)
			req.onDone = func() {
				if !streamToBuf.CompareAndDelete(streamId, req) {
					return
				}
				config.removeStreamWindow(streamIdU21)
				if activeStreams.Add(-1) == 0 && draining.Load() {
					_ = conn.Close()
				}
			}
			activeStreams.Add(1)
			config.getStreamWindow(streamIdU21)
			streamToBuf.Store(streamId, req)
			return req
		} else {
			return raw.(*h2RequestState)
		}
	}

	handleRequestHeader := func(req *h2RequestState) (*http.Request, []*ypb.KVPair, error) {
		var reqInstance = new(http.Request)
		var pairs []*ypb.KVPair
		hdec.SetEmitFunc(func(hf hpack.HeaderField) {
			// :authority -> host
			// :method -> method
			// :path -> requestUri
			// :schema -> schema
			switch ret := strings.ToLower(hf.Name); ret {
			case ":method":
				reqInstance.Method = strings.ToUpper(hf.Value)
			case ":path":
				reqInstance.RequestURI = hf.Value
			case ":authority":
				reqInstance.Host = hf.Value
			case ":scheme":
			default:
				if hf.IsPseudo() {
					log.Warnf("unhandled pseudo header: %s", hf.Name)
				} else {
					pairs = append(pairs, &ypb.KVPair{
						Key:   hf.Name,
						Value: hf.Value,
					})
				}
			}
		})
		_, err := hdec.Write(req.headerHPackBuf.Bytes())
		if err != nil {
			return nil, nil, err
		}
		return reqInstance, pairs, nil
	}

	for {
		rawFrame, err := frame.ReadFrame()
		if err != nil {
			if draining.Load() {
				_ = conn.Close()
				return nil
			}
			return utils.Errorf("h2 server read frame error: %v", err)
		}
		//log.Infof("h2 server read frame: %v", rawFrame)

		switch ret := rawFrame.(type) {
		case *http2.SettingsFrame:
			if ret.IsAck() {
				continue
			}

			ret.ForeachSetting(func(setting http2.Setting) error {
				switch setting.ID {
				case http2.SettingInitialWindowSize:
					if setting.Val <= 1<<31-1 {
						config.setPeerInitialWindowSize(setting.Val)
					}
				}
				return nil
			})

			frWriteMutex.Lock()
			err := frame.WriteSettingsAck()
			frWriteMutex.Unlock()
			if err != nil {
				return utils.Errorf("h2 server write settings ack error: %v", err)
			}
		case *http2.WindowUpdateFrame:
			if ret.StreamID == 0 {
				config.connWindowControl.increaseWindowSize(int64(ret.Increment))
			} else if sw, ok := config.streamWindows.Load(ret.StreamID); ok {
				sw.(*windowSizeControl).increaseWindowSize(int64(ret.Increment))
			}
		case *http2.HeadersFrame:
			// build request
			// log.Infof("h2 stream-id fetch header: %v", ret.StreamID)
			streamId := ret.StreamID
			req := getReq(streamId)
			if b := ret.HeaderBlockFragment(); len(b) > 0 {
				req.headerHPackBuf.Write(b)
			}
			if ret.StreamEnded() {
				req.bodyBuf.Close()
			}
			if ret.HeadersEnded() {
				reqInstance, pairs, err := handleRequestHeader(req)
				if err != nil {
					log.Errorf("hpack decode header failed: %s, close connection", err)
					conn.Close()
					return err
				}
				// log.Infof("h2 stream-id done header: %v", ret.StreamID)
				err = req.headerDone(reqInstance, pairs)
				if err != nil {
					return err
				}
			}

		case *http2.ContinuationFrame:
			req := getReq(ret.StreamID)
			if b := ret.HeaderBlockFragment(); len(b) > 0 {
				req.headerHPackBuf.Write(b)
			}
			if ret.HeadersEnded() {
				reqInstance, pairs, err := handleRequestHeader(req)
				if err != nil {
					log.Errorf("hpack decode header(continuation-frame) failed: %s, close connection", err)
					conn.Close()
					return err
				}
				// log.Infof("h2 stream-id done header: %v", ret.StreamID)
				err = req.headerDone(reqInstance, pairs)
				if err != nil {
					return err
				}
			}
		case *http2.DataFrame:
			// update window
			if len(ret.Data()) > 0 {
				frWriteMutex.Lock()
				err := frame.WriteWindowUpdate(0, uint32(len(ret.Data())))
				frWriteMutex.Unlock()
				if err != nil {
					return utils.Errorf("h2 server write window update error: %v", err)
				}
				frWriteMutex.Lock()
				err = frame.WriteWindowUpdate(ret.StreamID, uint32(len(ret.Data())))
				frWriteMutex.Unlock()
				if err != nil {
					return utils.Errorf("h2 server write window update error: %v", err)
				}
			}
			raw, ok := streamToBuf.Load(int(ret.StreamID))
			if !ok {
				continue
			}
			req := raw.(*h2RequestState)
			if len(ret.Data()) > 0 {
				req.bodyBuf.Write(ret.Data())
			}
			if ret.StreamEnded() {
				req.bodyBuf.Close()
			}
		case *http2.PingFrame:
			frWriteMutex.Lock()
			err := frame.WritePing(true, ret.Data)
			frWriteMutex.Unlock()
			if err != nil {
				return utils.Errorf("h2 server write ping error: %v", err)
			}
		case *http2.RSTStreamFrame:
			// close stream
			log.Infof("h2 stream-id closed: %v reason: %v", ret.StreamID, ret.ErrCode.String())
			if raw, ok := streamToBuf.Load(int(ret.StreamID)); ok {
				req := raw.(*h2RequestState)
				_ = req.Close()
				req.onDone()
			}
		case *http2.GoAwayFrame:
			if draining.CompareAndSwap(false, true) {
				if activeStreams.Load() == 0 {
					_ = conn.Close()
					return nil
				}
				// Keep receiving data and window updates for active streams.
				// A peer that leaves them incomplete must not block shutdown.
				drainTimeout := config.timeouts.FlowControl
				if drainTimeout <= 0 {
					drainTimeout = 30 * time.Second
				}
				_ = conn.SetReadDeadline(time.Now().Add(drainTimeout))
			}
		case *http2.PriorityFrame:
			// PRIORITY frames (RFC 7540 Section 6.3) are advisory hints from the browser
			// about stream scheduling preference. Safe to ignore — HTTP/3 has already
			// deprecated this mechanism in favor of the Extensible Priorities scheme.
		default:
			log.Warnf("h2 server unknown frame type: %T", ret)
			log.Infof("unhandled frame: %v", ret)
		}
	}
}

func ServeHTTP2Connection(conn net.Conn, handler func(header []byte, body io.ReadCloser) ([]byte, io.ReadCloser, error)) error {
	return serveH2(conn, conn, withH2Handler(handler))
}

// HTTP2ServerTimeouts bounds connection startup and stalled response writers.
type HTTP2ServerTimeouts struct {
	Preface     time.Duration
	FlowControl time.Duration
}

// ServeHTTP2ConnectionWithContext gives each downstream HTTP/2 stream its own
// context. Receiving RST_STREAM cancels only that stream.
func ServeHTTP2ConnectionWithContext(conn net.Conn, handler func(context.Context, []byte, io.ReadCloser) ([]byte, io.ReadCloser, error), timeouts ...HTTP2ServerTimeouts) error {
	return serveH2(conn, conn, withH2ContextHandler(handler), func(config *http2ConnectionConfig) {
		if len(timeouts) != 0 {
			config.timeouts = timeouts[0]
		}
	})
}
