//go:build windows

package crep

import (
	"context"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/privileged"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

// AddMITMRootCertIntoSystem 将 MITM 根证书添加到 Windows 系统信任库
// 使用 certutil 命令行工具操作证书存储
func AddMITMRootCertIntoSystem() error {
	ctx := context.Background()
	executor := privileged.NewExecutor("Install MITM Root Certificate")

	// 初始化 MITM 证书
	InitMITMCert()

	// 获取根证书
	ca, _, err := GetDefaultCaAndKey()
	if err != nil {
		return utils.Errorf("failed to get MITM root certificate: %v", err)
	}

	// 创建临时文件保存证书
	tmpFile := filepath.Join(os.TempDir(), "yaklang-mitm-ca.crt")
	err = os.WriteFile(tmpFile, ca, 0644)
	if err != nil {
		return utils.Errorf("failed to write certificate to temp file: %v", err)
	}
	defer os.Remove(tmpFile)

	// 构建安装脚本
	script := buildWindowsInstallCertScript(tmpFile)

	log.Info("installing MITM root certificate into Windows system trust store")
	output, err := executor.Execute(ctx, script,
		privileged.WithDescription("Install MITM root certificate for secure traffic inspection"),
		privileged.WithTitle("Install MITM Certificate"),
	)

	decodedOutput := decodeWindowsConsoleOutput(output)
	if err != nil {
		return utils.Errorf("failed to install certificate: %s, output: %s", err, decodedOutput)
	}

	log.Infof("certificate installation output: %s", decodedOutput)
	return nil
}

// WithdrawMITMRootCertFromSystem 从 Windows 系统信任库中移除 MITM 根证书
func WithdrawMITMRootCertFromSystem() error {
	ctx := context.Background()
	executor := privileged.NewExecutor("Remove MITM Root Certificate")

	// 构建移除脚本
	script := buildWindowsRemoveCertScript()

	log.Info("removing MITM root certificate from Windows system trust store")
	output, err := executor.Execute(ctx, script,
		privileged.WithDescription("Remove MITM root certificate from system"),
		privileged.WithTitle("Remove MITM Certificate"),
	)

	decodedOutput := decodeWindowsConsoleOutput(output)
	if err != nil {
		return utils.Errorf("failed to remove certificate: %s, output: %s", err, decodedOutput)
	}

	log.Infof("certificate removal output: %s", decodedOutput)
	return nil
}

func decodeWindowsConsoleOutput(output []byte) string {
	if len(output) == 0 {
		return ""
	}
	if utf8.Valid(output) {
		return string(output)
	}
	decoded, err := codec.GbkToUtf8(output)
	if err != nil {
		return string(output)
	}
	return string(decoded)
}
