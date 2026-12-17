package filesys

var Exports = map[string]any{
	"CopyToTemporary": CopyToTemporary,
	"CopyToRefLocal":  CopyToRefLocal,
	"Recursive":       Recursive,
	"Glance":          Glance,

	"onFS":         withYaklangFileSystem,
	"onReady":      withYaklangOnStart,
	"onStat":       withYaklangStat,
	"onStatEx":     withYaklangStatEx,
	"onFileStat":   withYaklangFileStat,
	"onFileStatEx": withYaklangFileStatEx,
	"onDirStat":    withYaklangDirStat,
	"onDirStatEx":  withYaklangDirStatEx,
	"onError":      withYaklangOnError,
	"dir":          WithDir,
	"SkipDir":      SkipDir,
	"SkipAll":      SkipAll,
}
