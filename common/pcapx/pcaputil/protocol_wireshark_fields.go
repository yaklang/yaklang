package pcaputil

func wiresharkExtendedDisplayBindings() []displayFieldBinding {
	var out []displayFieldBinding

	// VRRP v2/v3 (RFC 3768 / RFC 5798)
	for _, f := range []struct {
		name, label, key string
		typ              DisplayFieldType
		bits             int
	}{
		{"vrrp.version", "VRRP version", "Version", DisplayUnsigned, 8},
		{"vrrp.type", "VRRP packet type", "Type", DisplayUnsigned, 8},
		{"vrrp.virt_rtr_id", "VRRP virtual router ID", "Virtual Router ID", DisplayUnsigned, 8},
		{"vrrp.prio", "VRRP router priority", "Priority", DisplayUnsigned, 8},
		{"vrrp.addr_count", "VRRP virtual IP address count", "Address Count", DisplayUnsigned, 8},
		{"vrrp.adver_int", "VRRP advertisement interval", "Adver Interval", DisplayUnsigned, 16},
		{"vrrp.auth_type", "VRRP v2 authentication type", "Auth Type", DisplayUnsigned, 8},
		{"vrrp.checksum_valid", "VRRP checksum valid", "Checksum Valid", DisplayBoolean, 0},
	} {
		out = append(out, displayRoot("vrrp", f.name, f.label, f.typ, f.bits, "context", f.key))
	}
	for _, spec := range []struct {
		name, label, key string
		bits             int
	}{
		{"vrrp.ip_addr", "VRRP virtual IPv4 address", "IPv4 Addresses", 32},
		{"vrrp.ipv6_addr", "VRRP virtual IPv6 address", "IPv6 Addresses", 128},
	} {
		spec := spec
		out = append(out, displayCustom("vrrp", spec.name, spec.label, DisplayAddress, spec.bits, "context", func(e *ProtocolEvent, emit func(any), _ *displayProjection) {
			if e == nil {
				return
			}
			switch addrs := e.Session[spec.key].(type) {
			case []string:
				for _, addr := range addrs {
					emit(addr)
				}
			case []any:
				for _, addr := range addrs {
					emit(addr)
				}
			}
		}))
	}

	// EAPOL / IEEE 802.1X / WPA-EAPOL-Key
	for _, f := range []struct {
		name, label, key string
		typ              DisplayFieldType
		bits             int
	}{
		{"eapol.version", "EAPOL protocol version", "Version", DisplayUnsigned, 8},
		{"eapol.type", "EAPOL packet type", "Type", DisplayUnsigned, 8},
		{"eapol.len", "EAPOL body length", "Body Length", DisplayUnsigned, 16},
	} {
		out = append(out, displayRoot("eapol", f.name, f.label, f.typ, f.bits, "context", f.key))
	}
	for _, f := range []struct {
		name, label, parent, key string
		typ                      DisplayFieldType
		bits                     int
	}{
		{"eapol.keydes.type", "EAPOL-Key descriptor type", "Key Descriptor", "Descriptor Type", DisplayUnsigned, 8},
		{"eapol.keydes.key_info", "EAPOL-Key information bitmap", "Key Descriptor", "Key Information", DisplayUnsigned, 16},
		{"eapol.keydes.replay_counter", "EAPOL-Key replay counter", "Key Descriptor", "Replay Counter", DisplayUnsigned, 64},
		{"eapol.keydes.handshake_message", "EAPOL-Key observed handshake step", "Key Descriptor", "Handshake Message", DisplayString, 0},
		{"eap.code", "EAP code", "EAP", "Code", DisplayUnsigned, 8},
		{"eap.id", "EAP identifier", "EAP", "ID", DisplayUnsigned, 8},
		{"eap.type", "EAP method type", "EAP", "Type", DisplayUnsigned, 8},
		{"eap.identity", "EAP identity", "EAP", "Identity", DisplayString, 0},
	} {
		b := displayRoot("eapol", f.name, f.label, f.typ, f.bits, "context", "")
		b.path = []string{f.parent, f.key}
		out = append(out, b)
	}

	// Cisco Discovery Protocol (CDP v1/v2)
	for _, f := range []struct {
		name, label, key string
		typ              DisplayFieldType
		bits             int
	}{
		{"cdp.version", "CDP version", "Version", DisplayUnsigned, 8},
		{"cdp.ttl", "CDP holdtime TTL", "TTL", DisplayUnsigned, 8},
		{"cdp.deviceid", "CDP device ID", "Device ID", DisplayString, 0},
		{"cdp.portid", "CDP port ID", "Port ID", DisplayString, 0},
		{"cdp.platform", "CDP platform", "Platform", DisplayString, 0},
		{"cdp.software_version", "CDP software version", "Software Version", DisplayString, 0},
		{"cdp.capabilities", "CDP capability bitmask", "Capabilities", DisplayUnsigned, 32},
		{"cdp.native_vlan", "CDP native VLAN", "Native VLAN", DisplayUnsigned, 16},
		{"cdp.vtp_management_domain", "CDP VTP management domain", "VTP Management Domain", DisplayString, 0},
		{"cdp.duplex", "CDP duplex mode", "Duplex", DisplayString, 0},
	} {
		out = append(out, displayRoot("cdp", f.name, f.label, f.typ, f.bits, "context", f.key))
	}
	out = append(out, displayCustom("cdp", "cdp.nrgyz.ip_address", "CDP advertised IP address", DisplayAddress, 0, "context", func(e *ProtocolEvent, emit func(any), _ *displayProjection) {
		if e == nil {
			return
		}
		switch addrs := e.Session["Addresses"].(type) {
		case []string:
			for _, addr := range addrs {
				emit(addr)
			}
		case []any:
			for _, addr := range addrs {
				emit(addr)
			}
		}
	}))

	// sFlow v5 telemetry (UDP/6343)
	for _, f := range []struct {
		name, label, key string
		typ              DisplayFieldType
		bits             int
	}{
		{"sflow.version", "sFlow datagram version", "Version", DisplayUnsigned, 32},
		{"sflow.agent", "sFlow agent IP address", "Agent Address", DisplayAddress, 0},
		{"sflow.sub_agent_id", "sFlow sub-agent ID", "Sub-Agent ID", DisplayUnsigned, 32},
		{"sflow.sequence_number", "sFlow sequence number", "Sequence Number", DisplayUnsigned, 32},
		{"sflow.uptime", "sFlow agent uptime (ms)", "Uptime", DisplayUnsigned, 32},
		{"sflow.numsamples", "sFlow sample count", "Sample Count", DisplayUnsigned, 32},
		{"sflow.flow_sample.sampling_rate", "sFlow flow sample sampling rate", "Sampling Rate", DisplayUnsigned, 32},
	} {
		out = append(out, displayRoot("sflow", f.name, f.label, f.typ, f.bits, "context", f.key))
	}

	// FastCGI v1 (TCP/9000)
	for _, f := range []struct {
		name, label, key string
		typ              DisplayFieldType
		bits             int
	}{
		{"fcgi.version", "FastCGI protocol version", "Version", DisplayUnsigned, 8},
		{"fcgi.type", "FastCGI record type", "Type", DisplayUnsigned, 8},
		{"fcgi.id", "FastCGI request ID", "Request ID", DisplayUnsigned, 16},
		{"fcgi.role", "FastCGI role", "Role", DisplayUnsigned, 16},
		{"fcgi.app_status", "FastCGI application exit status", "App Status", DisplayUnsigned, 32},
		{"fcgi.protocol_status", "FastCGI protocol status", "Protocol Status", DisplayUnsigned, 8},
		{"fcgi.param.request_method", "FastCGI REQUEST_METHOD parameter", "Request Method", DisplayString, 0},
		{"fcgi.param.request_uri", "FastCGI REQUEST_URI parameter", "Request URI", DisplayString, 0},
		{"fcgi.param.script_filename", "FastCGI SCRIPT_FILENAME parameter", "Script Filename", DisplayString, 0},
		{"fcgi.param.http_host", "FastCGI HTTP_HOST parameter", "HTTP Host", DisplayString, 0},
	} {
		out = append(out, displayRoot("fastcgi", f.name, f.label, f.typ, f.bits, "context", f.key))
	}

	// SOCKS4 / SOCKS4a
	for _, f := range []struct {
		name, label, key string
		typ              DisplayFieldType
		bits             int
	}{
		{"socks4.version", "SOCKS4 version", "Version", DisplayUnsigned, 8},
		{"socks4.command", "SOCKS4 command", "Command", DisplayUnsigned, 8},
		{"socks4.result", "SOCKS4 reply code", "Result", DisplayUnsigned, 8},
		{"socks4.dstport", "SOCKS4 destination port", "Destination Port", DisplayUnsigned, 16},
		{"socks4.dstip", "SOCKS4 destination IPv4", "Destination Address", DisplayAddress, 32},
		{"socks4.dsthost", "SOCKS4a destination hostname", "Destination Host", DisplayString, 0},
		{"socks4.userid", "SOCKS4 user ID", "User ID", DisplayString, 0},
	} {
		out = append(out, displayRoot("socks4", f.name, f.label, f.typ, f.bits, "context", f.key))
	}

	return out
}
