package vpn

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxProfileSize = 1 << 20

// Read inline material without evaluating config files, scripts, or plugins.
func inlineOpenVPNProfile(profile string) (map[string]string, error) {
	blocks := make(map[string]string)
	var body strings.Builder
	tag := ""
	for _, raw := range strings.Split(profile, "\n") {
		line := strings.TrimSpace(raw)
		if tag != "" {
			if line == "</"+tag+">" {
				blocks[tag] = body.String()
				tag = ""
				body.Reset()
			} else {
				body.WriteString(line)
				body.WriteByte('\n')
			}
			continue
		}
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '<' {
			switch line {
			case "<ca>", "<cert>", "<key>":
				tag = line[1 : len(line)-1]
			default:
				return nil, errors.New("unsupported inline OpenVPN block")
			}
			if _, ok := blocks[tag]; ok {
				return nil, fmt.Errorf("duplicate OpenVPN %s block", tag)
			}
			continue
		}
		args := strings.Fields(line)
		switch args[0] {
		case "dev":
			if len(args) < 2 || !strings.HasPrefix(args[1], "tun") {
				return nil, errors.New("OpenVPN profile must use TUN")
			}
		case "proto":
			if len(args) < 2 || (args[1] != "udp" && args[1] != "udp4" && args[1] != "udp6") {
				return nil, errors.New("OpenVPN profile must use UDP")
			}
		case "tls-auth", "tls-crypt", "tls-crypt-v2", "compress", "comp-lzo", "secret", "auth-user-pass":
			return nil, fmt.Errorf("unsupported OpenVPN option %q", args[0])
		case "data-ciphers":
			if len(args) < 2 || !strings.Contains(":"+args[1]+":", ":AES-256-GCM:") {
				return nil, errors.New("OpenVPN profile must permit AES-256-GCM")
			}
		}
	}
	if tag != "" || blocks["ca"] == "" || blocks["cert"] == "" || blocks["key"] == "" {
		return nil, errors.New("expected inline OpenVPN CA, certificate and key")
	}
	return blocks, nil
}

// LoadClientFile registers a standard client profile. A WireGuard .conf
// contains its address. An OpenVPN .ovpn needs a server-assigned address.
func (n *Network) LoadClientFile(name, path string, address ...string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxProfileSize+1))
	if err != nil {
		return err
	}
	if len(data) > maxProfileSize {
		return errors.New("VPN profile is too large")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".conf":
		if len(address) != 0 {
			return errors.New("WireGuard reads the address from the profile")
		}
		return n.LoadWireGuardProfile(name, string(data))
	case ".ovpn":
		if len(address) != 1 {
			return errors.New("OpenVPN requires one server-assigned address")
		}
		return n.LoadOpenVPNProfile(name, address[0], string(data))
	default:
		return fmt.Errorf("unsupported VPN client profile extension %q", filepath.Ext(path))
	}
}

// SaveClientProfile writes private client credentials with owner-only
// permissions. A partial write never replaces an existing profile.
func SaveClientProfile(path, profile string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".yak-vpn-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.WriteString(profile); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
