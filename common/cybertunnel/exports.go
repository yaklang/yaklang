package cybertunnel

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/consts"
	dnslogbrokers "github.com/yaklang/yaklang/common/cybertunnel/brokers"
	"github.com/yaklang/yaklang/common/cybertunnel/tpb"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
	"google.golang.org/grpc"
	grpcMetadata "google.golang.org/grpc/metadata"
)

func GetTunnelServerExternalIP(addr string, secret string) (net.IP, error) {
	if addr == "" {
		return nil, utils.Errorf("empty addr")
	}

	addr = utils.AppendDefaultPort(addr, 64333)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if secret != "" {
		ctx = grpcMetadata.AppendToOutgoingContext(
			ctx,
			"authorization", fmt.Sprintf("bearer %v", secret),
		)
	}

	conn, err := grpc.Dial(
		addr,
		grpc.WithInsecure(),
		grpc.WithNoProxy(),
	)
	if err != nil {
		log.Debugf("grpc dial %s failed: %s", strconv.Quote(addr), err)
		return nil, err
	}
	defer conn.Close()

	client := tpb.NewTunnelClient(conn)
	rsp, err := client.RemoteIP(
		ctx, &tpb.Empty{},
	)
	if err != nil {
		log.Errorf("call remote-ip(%v) failed: %s", addr, err)
		return nil, err
	}
	log.Infof("tunnel server: %s", rsp.GetIPAddress())
	ipIns := net.ParseIP(rsp.GetIPAddress())
	if ipIns == nil {
		return nil, utils.Errorf("parse ip fialed: %s", rsp.GetIPAddress())
	}
	return ipIns, nil
}

func GetClient(ctx context.Context, addr, secret string) (context.Context, tpb.TunnelClient, *grpc.ClientConn, error) {
	addr = utils.AppendDefaultPort(addr, 64333)
	conn, err := grpc.Dial(
		addr,
		grpc.WithInsecure(),
		grpc.WithNoProxy(),
	)
	if err != nil {
		log.Errorf("dial %s failed: %s", addr, err)
		return ctx, nil, nil, err
	}

	// 设置密码
	if secret != "" {
		ctx = grpcMetadata.AppendToOutgoingContext(
			ctx,
			"authorization", fmt.Sprintf("bearer %v", secret),
		)
	}

	// create tunnel
	client := tpb.NewTunnelClient(conn)
	return ctx, client, conn, nil
}

func GetSupportDNSLogBrokersName() []string {
	return dnslogbrokers.BrokerNames()
}

func GetSupportDNSLogBroker(mode string) dnslogbrokers.DNSLogBroker {
	return dnslogbrokers.GetDNSLogBroker(mode)
}

func resolveLocalDNSLogBroker(mode string) (dnslogbrokers.DNSLogBroker, string, error) {
	if mode == "" || mode == "*" {
		mode = dnslogbrokers.Random()
	}
	broker, err := dnslogbrokers.Get(mode)
	if err != nil || broker == nil {
		label := mode
		if label == "" {
			label = "*"
		}
		return nil, label, utils.Errorf("get dnslog broker by local failed: dnsbroker [%s] no existed", label)
	}
	return broker, mode, nil
}

func RequireDNSLogDomainByLocal(mode string) (string, string, string, error) {
	broke, mode, err := resolveLocalDNSLogBroker(mode)
	if err != nil {
		return "", "", "", err
	}
	count := 0
	for {
		count++
		domain, token, err := broke.Require(15 * time.Second)
		if err != nil {
			if count > 3 {
				return "", "", "", utils.Errorf("require dns domain failed: %s", err)
			}

			if strings.Contains(strings.ToLower(err.Error()), "context deadline exceeded") {
				continue
			}
			return "", "", "", err
		}
		return domain, token, mode, nil
	}
}

func GetDNSLogClient(addr string) (tpb.DNSLogClient, *grpc.ClientConn, error) {
	addr = utils.AppendDefaultPort(addr, 64333)

	conn, err := grpc.Dial(
		addr,
		grpc.WithInsecure(),
		grpc.WithNoProxy(),
	)
	if err != nil {
		log.Errorf("dial %s failed: %s", addr, err)
		return nil, nil, err
	}
	return tpb.NewDNSLogClient(conn), conn, nil
}

func MirrorLocalPortToRemote(
	network string,
	localPort int,
	remotePort int,
	id string,
	addr,
	secret string,
	ctx context.Context,
	fs ...func(remoteAddr string, localAddr string),
) error {
	return MirrorLocalPortToRemoteEx(network, "127.0.0.1", localPort, remotePort, id, addr, secret, ctx, fs...)
}

func MirrorLocalPortToRemoteEx(
	network string,
	localHost string,
	localPort int,
	remotePort int,
	id string,
	addr,
	secret string,
	ctx context.Context,
	fs ...func(remoteAddr string, localAddr string),
) error {
	return MirrorLocalPortToRemoteWithRegisterEx(false, nil, "", "", network, localHost, localPort, remotePort, id, addr, secret, ctx, fs...)
}

func MirrorLocalPortToRemoteWithRegisterEx(
	enableRegister bool,
	pubKey []byte,
	grpcSecret string,
	verbose string,

	network string,
	localHost string,
	localPort int,
	remotePort int,
	id string,
	addr,
	secret string,
	ctx context.Context,
	fs ...func(remoteAddr string, localAddr string),
) (fErr error) {
	defer func() {
		if err := recover(); err != nil {
			fErr = fmt.Errorf("panic unexpected: %s", fErr)
		}
	}()
	if network == "" {
		network = "tcp"
	}
	addr = utils.AppendDefaultPort(addr, 64333)
	conn, err := grpc.Dial(
		addr,
		grpc.WithInsecure(),
		grpc.WithNoProxy(),
	)
	if err != nil {
		log.Errorf("dial %s failed: %s", addr, err)
		return err
	}
	defer conn.Close()

	// 设置密码
	if secret != "" {
		ctx = grpcMetadata.AppendToOutgoingContext(
			ctx,
			"authorization", fmt.Sprintf("bearer %v", secret),
		)
	}
	client := tpb.NewTunnelClient(conn)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	if enableRegister {
		rsp, err := client.RegisterTunnel(ctx, &tpb.RegisterTunnelRequest{
			PublicKeyPEM: pubKey,
			Secret:       grpcSecret,
			Verbose:      verbose,
		})
		if err != nil {
			return utils.Errorf("register grpc remote tunnel failed: %s", err)
		}
		id = rsp.Id
	}

	// create tunnel
	stream, err := client.CreateTunnel(ctx)
	if err != nil {
		log.Errorf("create tunnel call[%v] failed: %s", addr, err)
		return err
	}

	err = HoldingCreateTunnelClient(stream, localHost, localPort, remotePort, id, fs...)
	if err != nil {
		return err
	}
	return nil
}

func RequirePortByToken(
	token string,
	addr, secret string,
	ctx context.Context,
) (*tpb.RequireRandomPortTriggerResponse, error) {
	if addr == "" {
		addr = consts.GetDefaultPublicReverseServer()
	}

	count := 0
	var lastErr error
	for {
		count++
		reqCtx := utils.TimeoutContextSeconds(15)
		if ctx != nil {
			select {
			case <-ctx.Done():
				if lastErr != nil {
					return nil, wrapRandomPortBridgeError(addr, lastErr)
				}
				return nil, wrapRandomPortBridgeError(addr, ctx.Err())
			default:
			}
		}

		reqCtx, client, conn, err := GetClient(reqCtx, addr, secret)
		if err != nil {
			lastErr = err
			if count > 3 || !isBridgeRetryableError(err) {
				return nil, wrapRandomPortBridgeError(addr, err)
			}
			continue
		}

		rsp, err := client.RequireRandomPortTrigger(reqCtx, &tpb.RequireRandomPortTriggerParams{
			Token:      token,
			TTLSeconds: 60,
		})
		conn.Close()
		if err == nil {
			return rsp, nil
		}
		lastErr = err
		if count > 3 || !isBridgeRetryableError(err) {
			return nil, wrapRandomPortBridgeError(addr, err)
		}
	}
}

func isBridgeRetryableError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "context deadline exceeded") ||
		strings.Contains(msg, "deadlineexceeded") ||
		strings.Contains(msg, "waiting for new lb policy update")
}

func wrapRandomPortBridgeError(addr string, err error) error {
	if err == nil {
		return nil
	}
	if isBridgeRetryableError(err) {
		return utils.Errorf(
			"bridge random port allocation timed out or unavailable at %s (DNSLog on the same bridge may still work): %v",
			addr, err,
		)
	}
	return utils.Errorf("bridge random port allocation failed at %s: %v", addr, err)
}

func RequireHTTPLogDomainByRemote(addr string, i ...any) (string, string, string, error) {
	if addr == "" {
		addr = consts.GetDefaultPublicReverseServer()
	}
	ctx := context.Background()
	ctx, client, conn, err := GetClient(ctx, addr, "")
	if err != nil {
		return "", "", "", err
	}
	defer conn.Close()

	var rspRaw []byte
	if len(i) > 0 {
		rspRaw = codec.AnyToBytes(i[0])
	}

	count := 0
	for {
		count++
		rsp, err := client.RequireHTTPRequestTrigger(utils.TimeoutContextSeconds(10), &tpb.RequireHTTPRequestTriggerParams{
			ExpectedHTTPResponse: rspRaw,
		})
		if err != nil {
			if count > 3 {
				return "", "", "", utils.Errorf("require http domain failed: %s", err)
			}

			if strings.Contains(strings.ToLower(err.Error()), "context deadline exceeded") {
				continue
			}
			return "", "", "", err
		}
		return rsp.GetPrimaryUrl(), rsp.GetToken(), rsp.GetPrimaryHost(), nil
	}
}

func RequireDNSLogDomainByRemote(addr, mode string) (string, string, string, error) {
	if addr == "" {
		addr = consts.GetDefaultPublicReverseServer()
	}
	client, conn, err := GetDNSLogClient(addr)
	if err != nil {
		return "", "", "", err
	}
	defer conn.Close()

	count := 0
	for {
		count++
		rsp, err := client.RequireDomain(utils.TimeoutContextSeconds(10), &tpb.RequireDomainParams{Mode: mode})
		if err != nil {
			if count > 3 {
				return "", "", "", utils.Errorf("require dns domain failed: %s", err)
			}

			if strings.Contains(strings.ToLower(err.Error()), "context deadline exceeded") {
				continue
			}
			return "", "", "", err
		}
		return rsp.Domain, rsp.Token, rsp.Mode, nil
	}
}

func QueryExistedDNSLogEvents(addr, token, mode string) ([]*tpb.DNSLogEvent, error) {
	return QueryExistedDNSLogEventsEx(addr, token, mode, 10)
}

func QueryExistedHTTPLog(addr string, token string, timeout ...float64) (*tpb.QueryExistedHTTPRequestTriggerResponse, error) {
	f := 5.0
	if len(timeout) > 0 {
		f = timeout[0]
	}
	if f <= 0 {
		f = 5
	}

	if addr == "" {
		addr = consts.GetDefaultPublicReverseServer()
	}
	ctx := utils.TimeoutContextSeconds(f)
	ctx, client, conn, err := GetClient(ctx, addr, "")
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	for i := 0; i < 3; i++ {
		rsp, err := client.QueryExistedHTTPRequestTrigger(utils.TimeoutContextSeconds(f), &tpb.QueryExistedHTTPRequestTriggerRequest{
			Token: token,
		})
		if err != nil {
			if utils.IsErrorNetOpTimeout(err) {
				continue
			}
			return nil, err
		}
		return rsp, nil
	}
	return nil, utils.Error("fetch querying existed httplog failed")
}

func QueryExistedDNSLogEventsEx(addr, token, mode string, timeout ...float64) ([]*tpb.DNSLogEvent, error) {
	f := 5.0
	if len(timeout) > 0 {
		f = timeout[0]
	}
	if f <= 0 {
		f = 5
	}

	if addr == "" {
		addr = consts.GetDefaultPublicReverseServer()
	}
	client, conn, err := GetDNSLogClient(addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	dur := utils.FloatSecondDuration(f)
	ctx := utils.TimeoutContext(dur)
	count := 0
	for {
		rsp, err := client.QueryExistedDNSLog(ctx, &tpb.QueryExistedDNSLogParams{Token: token, Mode: mode})
		for _, event := range rsp.GetEvents() {
			dnslogbrokers.FixLegacyDNSLogCNTime(event)
		}
		select {
		case <-ctx.Done():
			if rsp != nil {
				return rsp.Events, nil
			}
			return nil, utils.Errorf("query dnslog timeout")
		default:
			if err != nil {
				time.Sleep(utils.JitterBackoff(dur/10, dur/3, count))
				count++
			} else {
				return rsp.Events, nil
			}
		}

	}
}

func QueryExistedDNSLogEventsByLocal(token, mode string) ([]*tpb.DNSLogEvent, error) {
	return QueryExistedDNSLogEventsByLocalEx(token, mode, 10)
}

func QueryExistedDNSLogEventsByLocalEx(token, mode string, timeout ...float64) ([]*tpb.DNSLogEvent, error) {
	f := 5.0
	if len(timeout) > 0 {
		f = timeout[0]
	}
	if f <= 0 {
		f = 5
	}

	broker, _, err := resolveLocalDNSLogBroker(mode)
	if err != nil {
		return nil, err
	}

	count := 0
	for {
		count++
		results, err := broker.GetResult(token, 15*time.Second)
		if err != nil {
			if count > 3 {
				return nil, utils.Errorf("retry query existed dnslog[retry: %v] failed: %s", count, err.Error())
			}

			reason := strings.ToLower(err.Error())
			if strings.Contains(reason, "i/o timeout") || strings.Contains(reason, "context deadline exceeded") {
				continue
			}
			return nil, err
		}
		return results, nil
	}
}

func QueryExistedRandomPortTriggerEvents(token, addr, secret string, ctx context.Context) (*tpb.RandomPortTriggerEvent, error) {
	if ctx == nil {
		ctx = utils.TimeoutContextSeconds(5)
	}

	ctx, client, conn, err := GetClient(ctx, addr, secret)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	events, err := client.QueryExistedRandomPortTrigger(ctx, &tpb.QueryExistedRandomPortTriggerRequest{Token: token})
	if err != nil {
		return nil, err
	}
	if len(events.Events) > 0 {
		return events.Events[0], nil
	}
	return nil, utils.Error("empty")
}

func QueryICMPLengthTriggerNotifications(length int, addr, secret string, ctx context.Context) (*tpb.ICMPTriggerNotification, error) {
	if ctx == nil {
		ctx = utils.TimeoutContextSeconds(10)
	}

	ctx, client, conn, err := GetClient(ctx, addr, secret)
	if err != nil {
		return nil, utils.Errorf("get yak bridge client failed: %s", err)
	}
	defer conn.Close()

	rsp, err := client.QuerySpecificICMPLengthTrigger(ctx, &tpb.QuerySpecificICMPLengthTriggerParams{Length: int32(length)})
	if err != nil {
		return nil, err
	}
	if len(rsp.Notifications) > 0 {
		return rsp.Notifications[0], nil
	}
	return nil, utils.Errorf("empty result (icmp length trigger[%v])", length)
}
