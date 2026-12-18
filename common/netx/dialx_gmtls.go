package netx

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/gmsm/gmtls"
	"github.com/yaklang/yaklang/common/log"
)

// 国密套件按密钥协商分两类：静态 ECC 与 ECDHE。CBC/GCM 为 SM4 不同模式，同族套件可放在同一轮 ClientHello。
var (
	eccGMTLSCipherSuitesCompat = []uint16{
		gmtls.GMTLS_ECC_SM4_CBC_SM3,
		gmtls.GMTLS_ECC_SM4_GCM_SM3,
	}
	ecdheGMTLSCipherSuitesCompat = []uint16{
		gmtls.GMTLS_ECDHE_SM4_CBC_SM3,
		gmtls.GMTLS_ECDHE_SM4_GCM_SM3,
	}
	allGMTLSCipherSuites = []uint16{
		gmtls.GMTLS_ECC_SM4_CBC_SM3,
		gmtls.GMTLS_ECC_SM4_GCM_SM3,
		gmtls.GMTLS_ECDHE_SM4_CBC_SM3,
		gmtls.GMTLS_ECDHE_SM4_GCM_SM3,
	}
)

// gmtlsCipherSuiteDialAttempts 返回国密握手每轮 ClientHello 的套件列表。
// - 已设置 CipherSuites：仅一轮（用户指定）
// - 关闭兼容模式（DisableCompat=true）：一轮、四套全开
// - 兼容模式（默认）：三轮 四套 → ECC×2 → ECDHE×2（首轮全发提高一次握手成功率）
func gmtlsCipherSuiteDialAttempts(base *gmtls.Config, disableCompat bool) [][]uint16 {
	if len(base.CipherSuites) > 0 {
		return [][]uint16{base.CipherSuites}
	}
	if disableCompat {
		return [][]uint16{allGMTLSCipherSuites}
	}
	return [][]uint16{
		allGMTLSCipherSuites,
		eccGMTLSCipherSuitesCompat,
		ecdheGMTLSCipherSuitesCompat,
	}
}

func shouldRetryGMTLSWithOtherCipherSuites(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "missing ServerKeyExchange message") ||
		strings.Contains(msg, "SM2 verification failure") ||
		strings.Contains(msg, "processServerKeyExchange") ||
		strings.Contains(msg, "server chose an unconfigured cipher suite") ||
		strings.Contains(msg, "handshake failure") ||
		strings.Contains(msg, "unconfigured cipher suite")
}

func dialTLSWithGMTLSCipherFallback(
	target string,
	config *dialXConfig,
	baseConfig *gmtls.Config,
	sni string,
	tlsTimeout time.Duration,
) (net.Conn, time.Duration, error) {
	attempts := gmtlsCipherSuiteDialAttempts(baseConfig, config.GMTLSDisableCompatMode)
	var lastErr error

	for i, cipherSuites := range attempts {
		tempTlsConfig := baseConfig.Clone()
		tempTlsConfig.GMSupport = &gmtls.GMSupport{WorkMode: gmtls.ModeGMSSLOnly}
		tempTlsConfig.CipherSuites = cipherSuites

		if config.Debug {
			log.Infof("dial %v gmtls cipher attempt %d/%d: cipher suites %v", target, i+1, len(attempts), cipherSuites)
		}

		conn, err := dialPlainTCPConnWithRetry(target, config)
		if err != nil {
			return nil, 0, err
		}

		startUpgrade := time.Now()
		// A Chrome/uTLS ClientHello is an ordinary TLS profile and cannot carry
		// the TLCP/GMSSL cipher suites required by this strategy.
		tlsConn, err := upgradeToTLSConnectionWithTimeout(config.Context, conn, sni, tempTlsConfig, tlsTimeout, nil, nil, config.TLSNextProto...)
		handshakeDur := time.Since(startUpgrade)
		if err == nil {
			return tlsConn, handshakeDur, nil
		}
		lastErr = err
		_ = conn.Close()
		if config.Context != nil && config.Context.Err() != nil {
			return nil, handshakeDur, config.Context.Err()
		}

		// 错误与套件无关（如连接被拒）时不必再换套件重连
		if !shouldRetryGMTLSWithOtherCipherSuites(err) {
			break
		}
		if i+1 < len(attempts) {
			if config.TraceInfo != nil {
				config.TraceInfo.TLSRetryCount++
			}
			config.TraceInfo.AddTLSRetryTip(fmt.Sprintf("国密 TLS 握手失败，已尝试切换国密 cipher suites（第 %d 轮）", i+2))
		}
		if config.Debug {
			log.Infof("dial %v gmtls cipher attempt %d failed: %v, retrying with next cipher set", target, i+1, err)
		}
	}

	return nil, 0, lastErr
}
