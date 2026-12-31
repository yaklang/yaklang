package yakgrpc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/reactservice"
	"github.com/yaklang/yaklang/common/ai/aiforge"
	"github.com/yaklang/yaklang/common/aibalanceclient"
	"github.com/yaklang/yaklang/common/browser"
	"github.com/yaklang/yaklang/common/imcontrol"
	"github.com/yaklang/yaklang/common/pcapx/pcapdb"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"

	"github.com/yaklang/yaklang/common/schema"

	_ "github.com/mattn/go-sqlite3"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/facades"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/yaklib/tools/dicts"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type Server struct {
	onlineClient onlineService
	ssaDatabase  *gorm.DB
	ypb.UnimplementedYakServer
	homeDir             string
	cacheDir            string
	_abandonedDatabase  *gorm.DB
	reverseServer       *facades.FacadeServer
	reverseServerMu     sync.Mutex
	mitmDiagnostics     sync.Map // session ID -> *mitmPipelineTracker
	profileDatabase     *gorm.DB
	projectDatabase     *gorm.DB
	projectReadDatabase *gorm.DB
	// imEngine 是 IM 远程控制引擎（可选，StartIMControl 启动后非 nil）。
	imEngine          *imcontrol.Engine
	pendingIMWelcomes map[string]imWelcomeTarget // 同 imEngine 一起由 imEngineMu 保护

	reActServiceMu sync.Mutex
	reActService   *reactservice.Service

	browserBridge *browser.ExtensionBridgeManager
	browserTasks  chan struct{}
	runtimeForges *aiforge.RuntimeForgeRegistry

	pcapManagerMu sync.Mutex
	pcapManager   *pcapdb.InstanceManager // Owned when the server has an explicit profile.

	// removeDatabasePath overrides the per-file removal syscall used by
	// DeleteProject so unit tests can deterministically inject partial failures
	// (main .db vs sidecars) across all platforms without global state.
	removeDatabasePath func(string) error
}

type ServerOpts func(config *ServerConfig)

type ServerConfig struct {
	reverseServerPort   int
	initFacadeServer    bool
	startCacheLog       bool
	profileDatabasePath string
	projectDatabasePath string
	browserBridge       bool
	browserBridgePort   int
	browserBridgeNative bool
}

func WithReverseServerPort(port int) ServerOpts {
	return func(config *ServerConfig) {
		config.reverseServerPort = port
	}
}

func WithInitFacadeServer(init bool) ServerOpts {
	return func(config *ServerConfig) {
		config.initFacadeServer = init
	}
}

func WithStartCacheLog() ServerOpts {
	return func(config *ServerConfig) {
		config.startCacheLog = true
	}
}

func WithProfileDatabasePath(p string) ServerOpts {
	return func(config *ServerConfig) {
		config.profileDatabasePath = p
	}
}

func WithProjectDatabasePath(p string) ServerOpts {
	return func(config *ServerConfig) {
		config.projectDatabasePath = p
	}
}

func WithBrowserExtensionBridge(port int) ServerOpts {
	return func(config *ServerConfig) {
		config.browserBridge = true
		config.browserBridgePort = port
	}
}

func WithNativeBrowserExtensionBridge() ServerOpts {
	return func(config *ServerConfig) {
		config.browserBridge = true
		config.browserBridgeNative = true
	}
}

func (s *Server) GetProfileDatabase() *gorm.DB {
	if s != nil && s.profileDatabase != nil {
		return s.profileDatabase
	}
	return consts.GetGormProfileDatabase()
}

func (s *Server) GetProjectDatabase() *gorm.DB {
	if s != nil && s.projectDatabase != nil {
		return s.projectDatabase
	}
	return consts.GetGormProjectDatabase()
}

// GetProjectReadDatabase returns only the optional dedicated read handle. A
// nil value means callers must use the normal project database.
func (s *Server) GetProjectReadDatabase() *gorm.DB {
	if s != nil && s.projectDatabase != nil {
		return s.projectReadDatabase
	}
	return consts.CaptureProjectDatabaseBinding().ReadDatabase
}

func (s *Server) getProjectDatabaseForHTTPFlowQuery(binding consts.ProjectDatabaseBinding) *gorm.DB {
	if s != nil && s.projectDatabase != nil {
		if s.projectReadDatabase != nil {
			return s.projectReadDatabase
		}
		return s.projectDatabase
	}
	if binding.ReadDatabase != nil {
		return binding.ReadDatabase
	}
	return binding.Database
}

func (s *Server) getAIMemoryVectorSingleton() *aiMemoryVectorSessionSingleton {
	if s == nil {
		return newAIMemoryVectorSessionSingleton(consts.GetGormProjectDatabase())
	}

	return newAIMemoryVectorSessionSingleton(consts.GetGormProjectDatabase())
}

func (s *Server) GetSSADatabase() *gorm.DB {
	if s != nil && s.ssaDatabase != nil {
		return s.ssaDatabase
	}
	return ssadb.GetDB()
}

func NewServer(opts ...ServerOpts) (*Server, error) {
	return NewServerWithLogCache(opts...)
}

func NewTestServer() (*Server, error) {
	// return newServerEx(false, startCacheLog)
	return newServerEx(
		WithStartCacheLog(),
		WithInitFacadeServer(false),
	)
}

func NewYakGRPCServerForHTTPGateway() (*Server, error) {
	return newServerEx(WithInitFacadeServer(false))
}

func NewServerWithLogCache(opts ...ServerOpts) (*Server, error) {
	// return newServerEx(true, startCacheLog)
	return newServerEx(opts...)
}

func newServerEx(opts ...ServerOpts) (*Server, error) {
	serverConfig := &ServerConfig{}
	for _, opt := range opts {
		opt(serverConfig)
	}

	yakitBase := consts.GetDefaultYakitBaseDir()
	_ = os.MkdirAll(yakitBase, 0o777)
	s := &Server{
		cacheDir:      yakitBase,
		browserTasks:  make(chan struct{}, 2),
		runtimeForges: aiforge.NewRuntimeForgeRegistry(),
	}
	if err := s.registerRuntimeForges(); err != nil {
		return nil, err
	}

	if len(serverConfig.profileDatabasePath) > 0 {
		db, err := consts.CreateProfileDatabase(serverConfig.profileDatabasePath)
		if err != nil {
			return nil, err
		}
		s.profileDatabase = db
	}

	if len(serverConfig.projectDatabasePath) > 0 {
		db, err := consts.CreateProjectDatabase(serverConfig.projectDatabasePath)
		if err != nil {
			return nil, err
		}
		s.projectDatabase = db
		readDB, err := consts.CreateProjectDatabaseReadOnly(serverConfig.projectDatabasePath)
		if err != nil {
			_ = db.Close()
			return nil, err
		}
		s.projectReadDatabase = readDB
	}

	if serverConfig.initFacadeServer {
		if err := s.ensureReverseServer(); err != nil {
			return nil, err
		}
	}

	err := s.init()
	if err != nil {
		return nil, err
	}
	if serverConfig.startCacheLog {
		utils.StartCacheLog(context.Background(), 200)
	}
	if serverConfig.browserBridge {
		identityPath := filepath.Join(s.cacheDir, "browser-extension", "identity.json")
		manager, managerErr := browser.NewExtensionBridgeManager(
			browser.NewExtensionBridgeFileIdentityStore(identityPath),
			func(revision uint64, event string) {
				yakit.BroadcastData(yakit.ServerPushType_BrowserExtension, map[string]interface{}{
					"revision": revision,
					"event":    event,
				})
			},
		)
		if managerErr != nil {
			log.Errorf("initialize browser extension bridge identity failed: %v", managerErr)
		} else {
			s.browserBridge = manager
			browser.SetActiveExtensionBridgeManager(manager)
			var startErr error
			if serverConfig.browserBridgeNative {
				startErr = manager.StartNative()
			} else {
				startErr = manager.Start(serverConfig.browserBridgePort)
			}
			if startErr != nil {
				log.Warnf("start browser extension bridge failed: %v", startErr)
			} else {
				log.Infof("browser extension bridge listening at %s", manager.Snapshot().URL)
			}
		}
	}
	return s, nil
}

func (s *Server) CloseBrowserExtensionBridge() error {
	if s == nil {
		return nil
	}
	if s.browserBridge == nil {
		return nil
	}
	browser.SetActiveExtensionBridgeManager(nil)
	return s.browserBridge.Close()
}

var YakitProfileTables = schema.ProfileTables

var YakitAllTables = schema.ProjectTables

func (s *Server) init() error {
	var err error

	//fd, err := os.Stat(s.cacheDir)
	//if err != nil {
	//	return err
	//}
	//howToFix := func() {
	//	log.Infof("数据库无写权限，请检查 [%v]", s.defaultDatabaseFile)
	//	if strings.Contains(strings.ToLower(fd.Mode().String()), "rw") {
	//		log.Info("可能的问题：数据库文件/或数据库文件所属的目录 owner 不匹配")
	//		log.Info("perhaps: the owner for [database file / resource dir] error")
	//		log.Info("解决方案(1)/try: chown -R [your-user-name] ~/yakit-projects")
	//		log.Info("解决方案(2)/or try: rm -rf ~/yakit-projects")
	//	}
	//}
	//
	//log.Infof("database dir[%v] mode: %v", s.cacheDir, fd.Mode())
	//fp, err := os.OpenFile(s.defaultDatabaseFile, os.O_RDWR, os.ModePerm)
	//if err != nil {
	//	log.Errorf("cannot open database for %v", err)
	//	howToFix()
	//	return err
	//}
	//fp.Close()
	err = s.initBasicData()
	if err != nil {
		log.Warnf("init database failed: %s", err)
		// howToFix()
		return err
	}

	return nil
}

// ensureReverseServer 按需启动反连服务：改动前由 NewServer 无条件创建并监听，
// 现在只在真正需要反连地址或注册 facade 资源时创建一次。
func (s *Server) ensureReverseServer() error {
	s.reverseServerMu.Lock()
	defer s.reverseServerMu.Unlock()
	if s.reverseServer != nil {
		return nil
	}
	return s.initFacadeServer()
}

func (s *Server) initFacadeServer() error {
	if s.reverseServer == nil {
		// 与重构前保持一致：监听随机可用端口，不固定反连端口。
		s.reverseServer = facades.NewFacadeServer("0.0.0.0", 0)
	}

	s.reverseServer.OnHandle(func(n *facades.Notification) {
		res, ok := remoteAddrConvertor.Get(n.RemoteAddr)
		if ok {
			n.RemoteAddr = res
		}
		_, _ = yakit.NewRisk(
			n.RemoteAddr,
			yakit.WithRiskParam_Title(fmt.Sprintf("reverse [%v] connection from %s", n.Type, n.RemoteAddr)),
			yakit.WithRiskParam_TitleVerbose(fmt.Sprintf(`接收到来自 [%v] 的反连[%v]`, n.RemoteAddr, n.Type)),
			yakit.WithRiskParam_RiskType(fmt.Sprintf(`reverse-%v`, n.Type)),
			yakit.WithRiskParam_Details(n),
			yakit.WithRiskParam_Token(n.Token),
		)
	})
	s.reverseServer.RemoteAddrConvertorHandler = func(s string) string {
		res, ok := remoteAddrConvertor.Get(s)
		if !ok {
			return s
		}
		return res
	}

	go func() {
		_run := func() {
			defer func() {
				if err := recover(); err != nil {
					log.Error(err)
				}
			}()

			err := s.reverseServer.ServeWithContext(context.Background())
			if err != nil {
				log.Error(err)
				return
			}
		}
		for {
			_run()
			time.Sleep(500 * time.Millisecond)
		}
	}()

	// 调用方拿到地址时端口必须已经确定，因此这里等一小会儿。
	if s.reverseServer.Port == 0 {
		deadline := time.Now().Add(2 * time.Second)
		for s.reverseServer.Port == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if s.reverseServer.Port == 0 {
			return utils.Error("reverse server port was not assigned")
		}
	}
	return nil
}

func (s *Server) initBasicData() error {
	// 初始化各种 payload
	var err error

	// 检查版本，如果版本和当前版本不匹配，自动删除缓存
	EngineVersionKey := "_YAKLANG_ENGINE_VERSION"
	if yakit.GetKey(s.GetProfileDatabase(), EngineVersionKey) != consts.GetYakVersion() {
		yakit.SetKey(s.GetProfileDatabase(), EngineVersionKey, consts.GetYakVersion())
		log.Info("yaklang core engine version changed... remove cache!")
		_ = aibalanceclient.ClearTempDirPreservingClientUserIDs(consts.GetDefaultYakitBaseTempDir())
	} else {
		log.Infof("yaklang core engine version: %v, cache is working!", consts.GetYakVersion())
	}

	if yakit.GetPayloadCountInGroup(s.GetProfileDatabase(), `user_top10`) <= 0 {
		err = yakit.SavePayloadGroup(s.GetProfileDatabase(), "user_top10", dicts.UsernameTop10)
		if err != nil {
			return err
		}
	}

	if yakit.GetPayloadCountInGroup(s.GetProfileDatabase(), `pass_top25`) <= 0 {
		err = yakit.SavePayloadGroup(s.GetProfileDatabase(), "pass_top25", dicts.PasswordTop25)
		if err != nil {
			return err
		}
	}
	return nil
}
