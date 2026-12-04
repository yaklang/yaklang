package filesys

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
)

const (
	FsMonitorCreate = "create" // dir
	FsMonitorWrite  = "write"
	FsMonitorRename = "rename"
	FsMonitorRemove = "remove"
	FsMonitorChmod  = "chmod"
	FsMonitorChange = "change"
	FsMonitorTouch  = "touch"
	FsMonitorDelete = "delete"
)

type MonitorEventHandler func(events *EventSet)

// type MonitorErrorsHandler func(error)
type Event struct {
	Path  string
	Op    string
	IsDir bool
}

type EventSet struct {
	Id           string
	CreateEvents []Event
	DeleteEvents []Event
	ChangeEvents []Event
}

func (set EventSet) IsEmpty() bool {
	if len(set.CreateEvents) == 0 && len(set.DeleteEvents) == 0 && len(set.ChangeEvents) == 0 {
		return true
	}
	return false
}

type YakFileMonitor struct {
	Events          chan *EventSet
	RecursiveFinish chan struct{} // recursive finish

	FileTreeMutex sync.Mutex
	FileTree      *FileNode

	WatchPatch   string
	PollInterval time.Duration

	Ctx        context.Context
	CancelFunc context.CancelFunc
}

func GetCurrentFileTree(path string) (*FileNode, error) {
	initFileNode := func(path string, info os.FileInfo, parent *FileNode, isRoot bool) *FileNode {
		return &FileNode{
			Path:     path,
			Children: make(map[string]*FileNode, 0),
			Parent:   parent,
			IsRoot:   isRoot,
			Info:     info,
		}
	}
	rootInfo, err := os.Stat(path)
	if err != nil {
		return nil, utils.Errorf("failed to watch path: %s", err)
	}
	var currentFileTree = initFileNode(path, rootInfo, nil, true)
	if !rootInfo.IsDir() {
		return currentFileTree, nil
	}

	onStat := func(isDir bool, path string, info os.FileInfo) error {
		newNode := initFileNode(path, info, currentFileTree, false)
		currentFileTree.Children[path] = newNode
		if isDir {
			currentFileTree = newNode
			return nil
		} else {
			return SkipAll
		}
	}

	onWalkEnd := func(path string) error {
		if !currentFileTree.IsRoot {
			currentFileTree = currentFileTree.Parent
		}
		return nil
	}

	// init file info map
	//
	// The monitor's snapshot is a user-facing tree, so macOS system metadata is
	// dropped here once, at the source: every event is a diff between two
	// snapshots (CompareFileTree), so filtering the snapshot also filters
	// CreateEvents / DeleteEvents / ChangeEvents.
	err = Recursive(path, WithStat(onStat), WithDirWalkEnd(onWalkEnd), WithFilterSystemMetadata())
	if err != nil {
		return nil, utils.Errorf("failed to watch path: %s", err)
	}
	return currentFileTree, nil
}

func (m *YakFileMonitor) UpdateFileTree() error {
	m.FileTreeMutex.Lock()
	defer m.FileTreeMutex.Unlock()
	var err error
	m.FileTree, err = GetCurrentFileTree(m.WatchPatch)
	return err
}

func (m *YakFileMonitor) SetFileTree(fileTree *FileNode) {
	m.FileTreeMutex.Lock()
	defer m.FileTreeMutex.Unlock()
	m.FileTree = fileTree
}

func WatchPath(ctx context.Context, path string, eventHandler MonitorEventHandler, opts ...WatchPathOption) (*YakFileMonitor, error) {
	ctx, cancelFunc := context.WithCancel(ctx)

	config := &watchPathConfig{
		PollInterval: 5 * time.Second,
	}
	for _, opt := range opts {
		opt(config)
	}

	m := &YakFileMonitor{
		Events:          make(chan *EventSet, 10),
		Ctx:             ctx,
		CancelFunc:      cancelFunc,
		RecursiveFinish: make(chan struct{}, 10),
		WatchPatch:      path,
		PollInterval:    config.PollInterval,
	}

	var err error
	m.FileTree, err = GetCurrentFileTree(path)
	if err != nil {
		return nil, utils.Errorf("failed to watch path: %s", err)
	}

	go func() {
		var lastScanError string
		for {
			time.Sleep(m.PollInterval)
			select {
			case <-m.Ctx.Done():
				return
			default:
				currentFileTree, err := GetCurrentFileTree(path)
				if err != nil {
					errText := err.Error()
					if errText != lastScanError {
						log.Errorf("failed to watch path: %s", err)
						lastScanError = errText
					}
					// The path may have been deleted or be temporarily
					// unreadable. Deliver an empty poll so fingerprint-based
					// consumers can still observe disappearance/recovery.
					m.Events <- &EventSet{}
					m.RecursiveFinish <- struct{}{}
					continue
				}
				lastScanError = ""
				m.Events <- CompareFileTree(m.FileTree, currentFileTree)
				m.RecursiveFinish <- struct{}{}
				m.SetFileTree(currentFileTree)
			}
		}
	}()

	//process event
	go func() {
		for {
			select {
			case <-m.Ctx.Done():
				return
			case <-m.RecursiveFinish:
				events := <-m.Events
				eventHandler(events)
			}
		}
	}()

	return m, nil
}

type watchPathConfig struct {
	PollInterval time.Duration
}

type WatchPathOption func(*watchPathConfig)

func WithPollInterval(interval time.Duration) WatchPathOption {
	return func(c *watchPathConfig) {
		c.PollInterval = interval
	}
}

func CompareFileTree(prev, current *FileNode) *EventSet {
	var events = &EventSet{
		CreateEvents: make([]Event, 0),
		DeleteEvents: make([]Event, 0),
		ChangeEvents: make([]Event, 0),
	}
	if prev == nil || current == nil {
		return events
	}
	if !(prev.IsDir() && current.IsDir()) {
		return events
	}
	pervNode := utils.CopyMapShallow(prev.Children)
	currentNode := utils.CopyMapShallow(current.Children)
	for {
		nextDepthPervNode := make(map[string]*FileNode, 0)
		nextDepthCurrentNode := make(map[string]*FileNode, 0)
		for k, c := range currentNode {
			if p, ok := pervNode[k]; ok && c.IsDir() == p.IsDir() {
				delete(pervNode, k)
				delete(currentNode, k)
				if p.IsDir() {
					for path, node := range p.Children {
						nextDepthPervNode[path] = node
					}
					for path, node := range c.Children {
						nextDepthCurrentNode[path] = node
					}
				}
			}
		}

		for k, _ := range currentNode {
			events.CreateEvents = append(events.CreateEvents, Event{Path: k, Op: FsMonitorCreate, IsDir: currentNode[k].IsDir()})
		}

		for k, _ := range pervNode {
			events.DeleteEvents = append(events.DeleteEvents, Event{Path: k, Op: FsMonitorDelete, IsDir: pervNode[k].IsDir()})
		}

		if len(nextDepthPervNode) == 0 && len(nextDepthCurrentNode) == 0 {
			break
		} else {
			pervNode = nextDepthPervNode
			currentNode = nextDepthCurrentNode
		}
	}
	return events
}
