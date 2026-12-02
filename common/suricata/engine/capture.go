package engine

import (
	"fmt"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/pcapx/pcaputil"
)

// CaptureOption returns the single pcaputil option that binds this engine to a
// capture. The engine owns exactly one default capture binding; create another
// engine when two captures need isolated adapter state.
func (e *StatefulEngine) CaptureOption() pcaputil.CaptureOption {
	return func(config *pcaputil.CaptureConfig) error {
		option, err := e.ensureCapture()
		if err != nil {
			return err
		}
		return option(config)
	}
}

// OpenPcapFile replays a pcap/pcapng file through the engine. Extra options
// keep pcapx semantics and are applied before the engine binding.
func (e *StatefulEngine) OpenPcapFile(filename string, options ...pcaputil.CaptureOption) error {
	option, err := e.ensureCapture()
	if err != nil {
		return err
	}
	return pcaputil.OpenPcapFile(filename, composeCaptureOptions(options, option)...)
}

// StartSniff captures from a live interface through the engine. Extra options
// keep pcapx semantics and are applied before the engine binding.
func (e *StatefulEngine) StartSniff(iface string, options ...pcaputil.CaptureOption) error {
	option, err := e.ensureCapture()
	if err != nil {
		return err
	}
	return pcaputil.Sniff(iface, composeCaptureOptions(options, option)...)
}

// CaptureStats reports adapter counters for the engine's default capture
// binding. It is also included in Stats().Capture.
func (e *StatefulEngine) CaptureStats() AdapterStats {
	if e == nil {
		return AdapterStats{}
	}
	e.captureMu.Lock()
	adapter := e.captureAdapter
	e.captureMu.Unlock()
	if adapter == nil {
		return AdapterStats{}
	}
	return adapter.Stats()
}

func (e *StatefulEngine) ensureCapture() (pcaputil.CaptureOption, error) {
	if e == nil {
		return nil, fmt.Errorf("nil stateful engine")
	}
	e.captureMu.Lock()
	defer e.captureMu.Unlock()
	if e.closed.Load() {
		return nil, fmt.Errorf("stateful engine is closed")
	}
	if e.captureOption != nil {
		return e.captureOption, nil
	}
	adapter, err := NewPcapAdapter(0, func(event InspectionEvent) {
		e.Handle(event)
	})
	if err != nil {
		return nil, err
	}
	// The engine accounts for physical events by timestamp. Its rules use
	// decoded packet and stream views, and Handle() consumes payload/reference
	// slices synchronously without retaining them past the call.
	adapter.physicalMetadataOnly = true
	adapter.borrowEventSlices = true
	adapter.skipNonTCPReDecode = func(packet gopacket.Packet) bool {
		if packet == nil || !e.hasDNSPlans.Load() || packet.Layer(layers.LayerTypeDNS) != nil {
			return true
		}
		udp, ok := packet.TransportLayer().(*layers.UDP)
		if !ok || udp == nil {
			return true
		}
		return udp.SrcPort != 53 && udp.DstPort != 53 && udp.SrcPort != 5353 && udp.DstPort != 5353
	}
	adapter.fastSkipTransaction = func(ev *pcaputil.ProtocolEvent) bool {
		if e.closed.Load() {
			return true
		}
		if e.disablePrefilter || ev == nil || ev.Status != "decoded" || ev.Completeness == "incomplete" || ev.Error != "" || (ev.Protocol == "dcerpc" && e.hasDCERPCPlans.Load()) {
			return false
		}
		ts := ev.Timestamp
		if ts.IsZero() {
			ts = time.Now()
		}
		if e.events.Add(1)%1024 == 0 {
			e.cleanupUDPFlows(ts)
			_, _ = e.store.Cleanup(ts)
		}
		e.transactions.Add(1)
		return true
	}
	parts := adapter.Options()
	option := func(config *pcaputil.CaptureConfig) error {
		for _, part := range parts {
			if part == nil {
				continue
			}
			if err := part(config); err != nil {
				return err
			}
		}
		if err := pcaputil.WithExtendedTunnelDecapsulation(true)(config); err != nil {
			return err
		}
		if err := pcaputil.WithProtocolCrossTransportSync(false)(config); err != nil {
			return err
		}
		// Skip pcaputil's eager binParser session/datagram dissection unless
		// unprefiltered transaction mode needs it; StatefulEngine tracks
		// SMB/DCE/RPC directly on stream bytes when prefiltering is active, and
		// pcaputil still retains transportNormalizer for tunnel decapsulation
		// and IP fragment reassembly.
		if !e.disablePrefilter {
			if err := pcaputil.WithOnProtocolMessage(nil)(config); err != nil {
				return err
			}
		}
		return nil
	}
	e.captureAdapter = adapter
	e.captureOption = option
	return option, nil
}

func composeCaptureOptions(options []pcaputil.CaptureOption, binding pcaputil.CaptureOption) []pcaputil.CaptureOption {
	composed := make([]pcaputil.CaptureOption, 0, len(options)+1)
	composed = append(composed, options...)
	composed = append(composed, binding)
	return composed
}
