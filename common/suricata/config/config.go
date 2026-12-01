package config

import (
	"encoding/binary"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	yaml "github.com/yaklang/yaklang/common/openapi/openapiyaml"
	"golang.org/x/exp/maps"
)

const DefaultConfigYaml = `
vars:
  # more specific is better for alert accuracy and performance
  address-groups:
    HOME_NET: "[192.168.0.1/16,10.0.0.0/8,172.16.0.0/12]"
    #HOME_NET: "[192.168.0.0/16]"
    #HOME_NET: "[10.0.0.0/8]"
    #HOME_NET: "[172.16.0.0/12]"
    #HOME_NET: "any"

    EXTERNAL_NET: "!$HOME_NET"
    #EXTERNAL_NET: "any"

    HTTP_SERVERS: "$HOME_NET"
    SMTP_SERVERS: "$HOME_NET"
    SQL_SERVERS: "$HOME_NET"
    DNS_SERVERS: "$HOME_NET"
    TELNET_SERVERS: "$HOME_NET"
    AIM_SERVERS: "$EXTERNAL_NET"
    DC_SERVERS: "$HOME_NET"
    DNP3_SERVER: "$HOME_NET"
    DNP3_CLIENT: "$HOME_NET"
    MODBUS_CLIENT: "$HOME_NET"
    MODBUS_SERVER: "$HOME_NET"
    ENIP_CLIENT: "$HOME_NET"
    ENIP_SERVER: "$HOME_NET"

  port-groups:
    HTTP_PORTS: "80"
    SHELLCODE_PORTS: "!80"
    ORACLE_PORTS: 1521
    SSH_PORTS: 22
    DNP3_PORTS: 20000
    MODBUS_PORTS: 502
    FILE_DATA_PORTS: "[$HTTP_PORTS,110,143]"
    FTP_PORTS: 21
    GENEVE_PORTS: 6081
    VXLAN_PORTS: 4789
    TEREDO_PORTS: 3544`

type Config struct {
	Vars map[string]*scope
}

// Clone returns an independent variable table. Scopes are immutable after they
// are installed, so they can be shared safely between parse configurations.
func (c *Config) Clone() *Config {
	cloned := NewConfig()
	if c == nil {
		return cloned
	}
	cloned.Vars = maps.Clone(c.Vars)
	return cloned
}

func (c *Config) RandPortVar(varName string) int {
	val := c.Vars[varName]
	if val == nil {
		return 0
	}
	return int(val.randInt())
}
func (c *Config) RandIpVar(varName string) string {
	val := c.Vars[varName]
	if val == nil {
		return ""
	}
	n := val.randInt()
	return fmt.Sprintf("%d.%d.%d.%d", n>>24, n>>16&0xff, n>>8&0xff, n&0xff)
}

// VarMatcher provides direct zero-map-lookup matching against a resolved
// Suricata address or port variable scope.
type VarMatcher struct {
	s *scope
}

// MatchAddr matches a pre-parsed netip.Addr without map lookup or big.Int
// allocation on IPv4 addresses.
func (m *VarMatcher) MatchAddr(addr netip.Addr) bool {
	if m == nil || m.s == nil || !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if addr.Is4() {
		b := addr.As4()
		return m.s.hasNumber(binary.BigEndian.Uint32(b[:]))
	}
	return m.s.hasNumberBigInt(new(big.Int).SetBytes(addr.AsSlice()))
}

// MatchPort matches a TCP/UDP port integer without map lookup or allocation.
func (m *VarMatcher) MatchPort(port int) bool {
	if m == nil || m.s == nil || port < 0 {
		return false
	}
	return m.s.hasNumber(uint32(port))
}

// EnumerateUint16 expands positive 16-bit port ranges held by m when their
// combined cardinality does not exceed maxCount. Returns ok=false for empty,
// inverted, non-uint16, or overly wide port groups.
func (m *VarMatcher) EnumerateUint16(maxCount int) ([]uint16, bool) {
	if m == nil || m.s == nil || len(m.s.subScopes) == 0 || maxCount <= 0 {
		return nil, false
	}
	total := 0
	for _, atom := range m.s.subScopes {
		if atom == nil || atom.start == nil || atom.end == nil ||
			atom.start.Sign() < 0 || !atom.start.IsUint64() || !atom.end.IsUint64() {
			return nil, false
		}
		lo, hi := atom.start.Uint64(), atom.end.Uint64()
		if lo > hi || hi > 65535 {
			return nil, false
		}
		total += int(hi - lo + 1)
		if total > maxCount {
			return nil, false
		}
	}
	if total == 0 {
		return nil, false
	}
	ports := make([]uint16, 0, total)
	for _, atom := range m.s.subScopes {
		lo, hi := int(atom.start.Uint64()), int(atom.end.Uint64())
		for p := lo; p <= hi; p++ {
			ports = append(ports, uint16(p))
		}
	}
	return ports, true
}

// LookupVar resolves varName once so hot-path AddressRule/PortRule matching
// avoids repeated string map hashing.
func (c *Config) LookupVar(varName string) *VarMatcher {
	if c == nil || c.Vars == nil || varName == "" {
		return nil
	}
	val, ok := c.Vars[varName]
	if !ok || val == nil {
		return nil
	}
	return &VarMatcher{s: val}
}

func (c *Config) HasVar(varName string) bool {
	_, ok := c.Vars[varName]
	return ok
}
func (c *Config) MatchVar(varName string, s any) bool {
	if c.Vars == nil {
		return false
	}
	val, ok := c.Vars[varName]
	if !ok {
		return false
	}
	switch ret := s.(type) {
	case string:
		ip := net.ParseIP(ret)
		if ip != nil {
			return val.hasNumberBigInt(ipToBigInt(ip))
		}
		return false
	case int:
		return val.hasNumber(uint32(ret))
	case int64:
		return val.hasNumber(uint32(ret))
	case uint32:
		return val.hasNumber(uint32(ret))
	}
	return false
}

// MatchAddr matches a pre-parsed netip.Addr against an address-group variable
// without string parsing or big.Int allocation on IPv4 addresses.
func (c *Config) MatchAddr(varName string, addr netip.Addr) bool {
	if c == nil || c.Vars == nil || !addr.IsValid() {
		return false
	}
	val, ok := c.Vars[varName]
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if addr.Is4() {
		b := addr.As4()
		return val.hasNumber(binary.BigEndian.Uint32(b[:]))
	}
	return val.hasNumberBigInt(new(big.Int).SetBytes(addr.AsSlice()))
}

func NewConfig() *Config {
	cfg := &Config{
		Vars: map[string]*scope{},
	}
	cfg.addVarWithVarGetter("port", "ANY_PORT", "any", func(typ, name string) error {
		return nil
	})
	cfg.addVarWithVarGetter("port", "ANY_IP", "any", func(typ, name string) error {
		return nil
	})
	return cfg
}

func ipToBigInt(ipIns net.IP) *big.Int {
	// 确保IP地址是正确的格式
	if ip4 := ipIns.To4(); ip4 != nil {
		// IPv4
		result := new(big.Int)
		return result.SetBytes(ip4)
	} else {
		// IPv6
		ip6 := ipIns.To16()
		if ip6 == nil {
			return big.NewInt(0)
		}
		result := new(big.Int)
		return result.SetBytes(ip6)
	}
}

// 为了保持向后兼容，保留原有函数
func ipToUint32(ipIns net.IP) uint32 {
	result := ipToBigInt(ipIns)
	// 如果是IPv6地址，取最后32位
	if result.BitLen() > 32 {
		mask := new(big.Int).SetUint64(0xFFFFFFFF)
		result.And(result, mask)
	}
	return uint32(result.Uint64())
}

func (c *Config) addVarWithVarGetter(varType string, name string, v any, getter func(typ, name string) error) error {
	req := func(name string) error {
		err := getter(varType, name)
		if err != nil {
			return fmt.Errorf("get var `%s` failed: %v", name, err)
		}
		if _, ok := c.Vars[name]; !ok {
			return fmt.Errorf("get var `%s` failed: not found", name)
		}
		return nil
	}
	var getVar func(v any) (*scope, bool, error)
	getVar = func(v any) (*scope, bool, error) {
		switch ret := v.(type) {
		case string:
			if v == "any" {
				switch varType {
				case "ip":
					return newScope(0, 0xfffffffe), true, nil
				case "port":
					return newScope(0, 0xffff), true, nil
				default:
					return newScope(0, 0xfffffffe), true, nil
				}
			}
			n, err := strconv.Atoi(ret)
			if err == nil {
				return newScope(uint32(n), uint32(n)), true, nil
			}
			ret = strings.TrimSpace(ret)
			if v := net.ParseIP(ret); v != nil {
				n := ipToBigInt(v)
				return newScopeBigInt(n, n), true, nil
			}
			_, ipNet, err := net.ParseCIDR(ret)
			if err == nil {
				startIP := ipNet.IP.To4()
				var endIP = make(net.IP, 4)
				copy(endIP, startIP)
				for i := range ipNet.Mask {
					endIP[i] |= ^ipNet.Mask[i]
				}
				return newScopeBigInt(ipToBigInt(startIP), ipToBigInt(endIP)), true, nil
			}
			if strings.HasPrefix(ret, "$") {
				refVarName := ret[1:]
				err := req(refVarName)
				if err != nil {
					return nil, false, err
				}
				return c.Vars[refVarName], true, nil
			}
			if strings.HasPrefix(ret, "!") {
				refVarName := ret[1:]
				if strings.HasPrefix(refVarName, "$") {
					varName := strings.Trim(refVarName, "$")
					err := req(varName)
					if err != nil {
						return nil, false, err
					}
					sc := c.Vars[varName]
					return sc.not(), true, nil
				} else {
					val, ok, err := getVar(refVarName)
					if err != nil {
						return nil, false, err
					}
					if !ok {
						return nil, false, nil
					}
					return val.not(), true, nil
				}
			}
			if strings.HasPrefix(ret, "[") && strings.HasSuffix(ret, "]") {
				ret = strings.Trim(ret, "[]")
				eles := strings.Split(ret, ",")
				res := newEmptyScope()
				for _, ele := range eles {
					ele = strings.TrimSpace(ele)
					val, ok, err := getVar(ele)
					if err != nil {
						return nil, false, err
					}
					if !ok {
						return nil, false, fmt.Errorf("parse suricata config var element `%s` failed", ele)
					}
					res.add(val)
				}

				return res, true, nil
			}
		case int:
			return newScope(uint32(ret), uint32(ret)), true, nil
		case int64:
			return newScope(uint32(ret), uint32(ret)), true, nil
		case float64:
			return newScope(uint32(ret), uint32(ret)), true, nil
		}
		return nil, false, nil
	}
	newVal, ok, err := getVar(v)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("parse suricata config var `%s` failed", name)
	}
	c.Vars[name] = newVal
	return nil
}
func (c *Config) AddVar(name string, v any) error {
	return c.addVarWithVarGetter("", name, v, func(typ, name string) error {
		return nil
	})
}

var DefaultConfig = NewConfig()

func init() {
	config, err := ParseSuricataConfig(DefaultConfigYaml)
	if err != nil {
		log.Errorf("initing suricata default config failed: %v", err)
		return
	}
	DefaultConfig = config
}
func ParseSuricataConfig(yamlContent string) (*Config, error) {
	config := NewConfig()
	configMap := map[string]any{}
	err := yaml.Unmarshal([]byte(yamlContent), &configMap)
	if err != nil {
		log.Errorf("initing suricata default config failed: %v", err)
	}
	ipVarMaps := map[string]any{}
	portVarMaps := map[string]any{}
	varsData := configMap["vars"]
	if varsData != nil {
		if varGroupMap, ok := varsData.(map[string]any); ok {
			addressGroup := varGroupMap["address-groups"]
			if addressGroup != nil {
				if addressGroupMap, ok := addressGroup.(map[string]any); ok {
					maps.Copy(ipVarMaps, addressGroupMap)
				}
			}
			portGroup := varGroupMap["port-groups"]
			if portGroup != nil {
				if portGroupMap, ok := portGroup.(map[string]any); ok {
					maps.Copy(portVarMaps, portGroupMap)
				}
			}
		}
	}

	keys := maps.Keys(ipVarMaps)
	keys = append(keys, maps.Keys(portVarMaps)...)

	var varGetter func(typ string, key string) error
	varGetter = func(typ string, key string) error {
		if _, ok := config.Vars[key]; ok {
			return nil
		}
		var val any
		if typ == "ip" {
			v, ok := ipVarMaps[key]
			if !ok {
				return fmt.Errorf("get var `%s` failed: not found", key)
			}
			val = v
		} else {
			v, ok := portVarMaps[key]
			if !ok {
				return fmt.Errorf("get var `%s` failed: not found", key)
			}
			val = v
		}

		err = config.addVarWithVarGetter(typ, key, val, varGetter)
		if err != nil {
			return fmt.Errorf("get var `%s` failed: %w", key, err)
		}
		return nil
	}
	for _, key := range maps.Keys(ipVarMaps) {
		err := config.addVarWithVarGetter("ip", key, ipVarMaps[key], varGetter)
		if err != nil {
			return nil, fmt.Errorf("initing suricata default config failed: %v", err)
		}
	}
	for _, key := range maps.Keys(portVarMaps) {
		err := config.addVarWithVarGetter("port", key, portVarMaps[key], varGetter)
		if err != nil {
			return nil, fmt.Errorf("initing suricata default config failed: %v", err)
		}
	}
	return config, nil
}
