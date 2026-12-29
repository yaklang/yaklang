package ssa

type LanguageConfigOpt func(config *LanguageConfig)

func (b *FunctionBuilder) SetLanguageConfig(opts ...LanguageConfigOpt) {
	newConfig := NewLanguageConfig()
	b.GetProgram().Application.config = newConfig
	for _, opt := range opts {
		opt(newConfig)
	}
}
func WithLanguageConfigBind(bind bool) LanguageConfigOpt {
	return func(config *LanguageConfig) {
		config.isBindLanguage = bind
	}
}
func WithLanguageConfigSupportConstMethod(support bool) LanguageConfigOpt {
	return func(config *LanguageConfig) {
		config.isSupportConstMethod = support
	}
}

// WithDynamicMemberReads lets a frontend retain the receiver as the
// dependency when the concrete field of a formal is only known at runtime.
func WithDynamicMemberReads(enabled bool) LanguageConfigOpt {
	return func(config *LanguageConfig) { config.dynamicMemberReads = enabled }
}

func WithLanguageConfigTryBuildValue(try bool) LanguageConfigOpt {
	return func(config *LanguageConfig) {
		config.isTryBuildValue = try
	}
}
func WithLanguageConfigSupportClass(support bool) LanguageConfigOpt {
	return func(config *LanguageConfig) {
		config.isSupportClass = support
	}
}
func WithLanguageConfigVirtualImport(virtual bool) LanguageConfigOpt {
	return func(config *LanguageConfig) {
		config.VirtualImport = virtual
	}
}
func WithLanguageConfigShouldBuild(f func(filename string) bool) LanguageConfigOpt {
	return func(config *LanguageConfig) {
		config.ShouldBuild = f
	}
}
func WithLanguageBuilder(builder Builder) LanguageConfigOpt {
	return func(config *LanguageConfig) {
		config.LanguageBuilder = builder
	}
}

func WithLanguageConfigIsSupportClassStaticModifier(support bool) LanguageConfigOpt {
	return func(config *LanguageConfig) {
		config.isSupportClassStaticModifier = support
	}
}
func WithLanguageConfigAllowStaticMemberAccessByInstance(allow bool) LanguageConfigOpt {
	return func(config *LanguageConfig) {
		config.allowStaticMemberAccessByInstance = allow
	}
}

// WithLanguageConfigResolveGlobalOnDemand makes the core resolve a package
// global from the blueprint at the point of use instead of copying every
// global into each function scope. The core must not branch on a concrete
// language, so the frontend that wants this behavior declares it here.
func WithLanguageConfigResolveGlobalOnDemand(onDemand bool) LanguageConfigOpt {
	return func(config *LanguageConfig) {
		config.resolveGlobalOnDemand = onDemand
	}
}

func (b *FunctionBuilder) isBindLanguage() bool {
	config := b.GetProgram().Application.config
	if config == nil {
		log.Errorf("[BUG]BindLanguage config is not init")
		return false
	}
	return config.isBindLanguage
}

func (b *FunctionBuilder) isTryBuildValue() bool {
	config := b.GetProgram().Application.config
	if config == nil {
		log.Errorf("[BUG]TryBuildValue config is not init")
		return false
	}
	return config.isTryBuildValue
}

func (b *FunctionBuilder) isSupportClass() bool {
	config := b.GetProgram().Application.config
	if config == nil {
		log.Errorf("[BUG]SupportClass config is not init")
		return false
	}
	return config.isSupportClass
}
func (b *FunctionBuilder) IsVirtualImport() bool {
	config := b.GetProgram().Application.config
	if config == nil {
		log.Errorf("[BUG]SupportClass config is not init")
		return false
	}
	return config.VirtualImport
}
func (b *FunctionBuilder) isSupportClassStaticModifier() bool {
	config := b.GetProgram().Application.config
	if config == nil {
		log.Errorf("[BUG]SupportClassStaticModifier config is not init")
		return false
	}
	return config.isSupportClassStaticModifier
}
func (b *FunctionBuilder) resolveGlobalOnDemand() bool {
	config := b.GetProgram().Application.config
	if config == nil {
		return false
	}
	return config.resolveGlobalOnDemand
}

func (b *FunctionBuilder) allowStaticMemberAccessByInstance() bool {
	config := b.GetProgram().Application.config
	if config == nil {
		log.Errorf("[BUG]AllowStaticMemberAccessByInstance config is not init")
		return false
	}
	return config.allowStaticMemberAccessByInstance
}

type LanguageConfig struct {
	isBindLanguage     bool
	isTryBuildValue    bool
	dynamicMemberReads bool
	// Support obtaining static members and static method, even if the class is not instantiated.
	isSupportClass                    bool
	isSupportClassStaticModifier      bool
	allowStaticMemberAccessByInstance bool

	//script Language need to handle call method
	isSupportConstMethod bool

	VirtualImport   bool
	VirtualGetter   bool
	ShouldBuild     func(fileName string) bool
	LanguageBuilder Builder

	// resolveGlobalOnDemand is a frontend capability bit. See
	// WithLanguageConfigResolveGlobalOnDemand.
	resolveGlobalOnDemand bool
	lexicalLocals         bool
}

func NewLanguageConfig() *LanguageConfig {
	return &LanguageConfig{
		isBindLanguage:                    false,
		isTryBuildValue:                   false,
		isSupportClass:                    false,
		isSupportClassStaticModifier:      false,
		allowStaticMemberAccessByInstance: false,
		isSupportConstMethod:              false,
		ShouldBuild: func(fileName string) bool {
			return false
		},
	}
}

// WithLanguageConfigLexicalLocals makes formal parameters local and keeps
// writes to shadowing locals out of the program's package bindings.
func WithLanguageConfigLexicalLocals(enable bool) LanguageConfigOpt {
	return func(config *LanguageConfig) { config.lexicalLocals = enable }
}

func (b *FunctionBuilder) lexicalLocals() bool {
	p := b.GetProgram()
	return p != nil && p.Application != nil && p.Application.config != nil && p.Application.config.lexicalLocals
}
