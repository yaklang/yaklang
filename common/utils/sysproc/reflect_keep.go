package sysproc

// gopsutil process structs returned to scripts: a *process.Process comes from
// ProcessesWatcher.GetAllProcesses and its methods return the rest.
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.Process
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.IOCountersStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.MemoryInfoStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.MemoryInfoExStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.MemoryMapsStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.NumCtxSwitchesStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.OpenFilesStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.RlimitStat

// gopsutil cpu/net structs returned by process.Process.Threads and
// ProcessesWatcher.DetectProcessConnections.
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/cpu.TimesStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/net.ConnectionStat
