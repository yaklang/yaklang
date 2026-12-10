package crep

import (
	"crypto/x509"
	"encoding/pem"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/tlsutils"
)

// The Windows install and removal scripts look the MITM root certificate up in
// the trust stores by its common name, so that name has to be the CN of the CA
// this build actually generates. A missing test here is what let the scripts
// keep looking for the old "Yaklang MITM CA" name after the CN changed.
func TestWindowsCertScriptsUseGeneratedMITMRootCommonName(t *testing.T) {
	ca, _, err := tlsutils.GenerateSelfSignedCertKey("mitmserver", nil, nil)
	require.NoError(t, err)

	block, _ := pem.Decode(ca)
	require.NotNil(t, block)
	cert, err := x509.ParseCertificate(block.Bytes)
	require.NoError(t, err)
	require.NotEmpty(t, cert.Subject.CommonName)

	require.Equal(t, cert.Subject.CommonName, mitmRootCertCommonName)

	installScript := buildWindowsInstallCertScript(`C:\temp\yak-mitm-ca.crt`)
	require.Contains(t, installScript, `set "CERT_NAME=`+cert.Subject.CommonName+`"`)
	// The rendered script must still expand its runtime variables at execution
	// time, so fmt.Sprintf escaping has to survive the templating.
	require.Contains(t, installScript, `if not exist "%CERT_PATH%" (`)
	require.Contains(t, installScript, `certutil -addstore Root "%CERT_PATH%"`)
	require.Contains(t, installScript, `certutil -store Root "%CERT_NAME%" >nul 2>&1`)
	require.Contains(t, installScript, `if %ERRORLEVEL% equ 0 (`)

	removeScript := buildWindowsRemoveCertScript()
	require.Contains(t, removeScript, `set "CERT_NAME=`+cert.Subject.CommonName+`"`)
	require.Contains(t, removeScript, `certutil -delstore -user Root "%CERT_NAME%"`)
	require.Contains(t, removeScript, `if %FOUND% equ 0 (`)
	// The nested verification must re-read the error level after the second
	// certutil call, so it uses delayed expansion instead of a stale %ERRORLEVEL%.
	require.Contains(t, removeScript, `if !ERRORLEVEL! neq 0 (`)
}
