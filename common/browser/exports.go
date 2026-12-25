package browser

var Exports = map[string]interface{}{
	"Open":     Open,
	"Get":      Get,
	"List":     List,
	"Close":    CloseByID,
	"CloseAll": CloseAll,

	"HaveBrowserInstalled": HaveBrowserInstalled,
	"ExtensionStatus":      ExtensionBridgeStatus,
	"ExtensionCall":        CallExtensionBridge,
	"ExtensionWaitEvent":   WaitExtensionBridgeEvent,

	"id":                WithID,
	"headless":          WithHeadless,
	"proxy":             WithProxy,
	"timeout":           WithTimeout,
	"exePath":           WithExePath,
	"userDataDir":       WithUserDataDir,
	"profileDirectory":  WithProfileDirectory,
	"args":              WithArgs,
	"ignoreDefaultArgs": WithIgnoreDefaultArgs,
	"wsAddress":         WithWsAddress,
	"controlURL":        WithControlURL,
	"noSandBox":         WithNoSandBox,
	"leakless":          WithLeakless,
}
