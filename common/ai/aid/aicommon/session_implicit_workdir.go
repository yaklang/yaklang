package aicommon

import "github.com/yaklang/yaklang/common/yakgrpc/yakit"

// GetImplicitWorkDir is read-only: prompt rendering must not create directories
// or mutate session metadata. WorkDir/GetOrCreateWorkDir remain artifact paths.
func (c *Config) GetImplicitWorkDir() string {
	c.implicitWorkDirMu.RLock()
	defer c.implicitWorkDirMu.RUnlock()
	return c.implicitWorkDir
}

// EnsureImplicitWorkDir runs during ReAct initialization, before prompt
// construction. Parent/child invokers share the initialized session directory.
func (c *Config) EnsureImplicitWorkDir() error {
	c.implicitWorkDirMu.Lock()
	defer c.implicitWorkDirMu.Unlock()
	if c.implicitWorkDir != "" {
		return nil
	}
	dir, err := yakit.EnsureAISessionImplicitWorkDir(c.aiWorkSpaceBindingDatabase(), c.PersistentSessionId)
	if err != nil {
		return err
	}
	c.implicitWorkDir = dir
	return nil
}

func withImplicitWorkDir(dir string) ConfigOption {
	return func(c *Config) error {
		c.implicitWorkDirMu.Lock()
		defer c.implicitWorkDirMu.Unlock()
		c.implicitWorkDir = dir
		return nil
	}
}
