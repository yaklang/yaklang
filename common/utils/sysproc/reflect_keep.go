package sysproc

// gopsutil process structs returned by *process.Process methods (Process is
// discovered first-hand from ProcessesWatcher.GetAllProcesses).
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.IOCountersStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.MemoryInfoStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.MemoryInfoExStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.MemoryMapsStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.NumCtxSwitchesStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.OpenFilesStat
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/process.RlimitStat

// gopsutil cpu struct returned by process.Process.Threads.
//yak:reflect-keep type:github.com/shirou/gopsutil/v4/cpu.TimesStat
