package bruteutils

import (
	"bufio"
	"bytes"
	"container/list"
	"context"
	"errors"
	"fmt"
	"io/ioutil"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/brute/core"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/mutate"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/mixer"
)

type BruteItem struct {
	Type         string
	Target       string
	Username     string
	Password     string
	Context      context.Context
	OracleConfig *OracleConfig
}

func (b *BruteItem) Result() *BruteItemResult {
	return &BruteItemResult{
		Type:             b.Type,
		Ok:               false,
		Finished:         false,
		UserEliminated:   false,
		OnlyNeedPassword: false,
		Target:           b.Target,
		Username:         b.Username,
		Password:         b.Password,
	}
}

// String 返回脱敏表示：密码只保留不可逆摘要，绝不输出明文。
func (b *BruteItem) String() string {
	return fmt.Sprintf("%s:%s@%v", b.Username, RedactPassword(b.Password), b.Target)
}

type targetProcessing struct {
	Target    string
	Swg       *utils.SizedWaitGroup
	count     int32
	Items     []*BruteItem
	Finished  bool
	completed atomic.Bool
}

func (t *targetProcessing) GetCurrentCount() int {
	return int(atomic.LoadInt32(&t.count))
}

func (t *targetProcessing) Finish() {
	t.Finished = true
}

type BruteUtil struct {
	oracleConfig         *OracleConfig
	processes            sync.Map
	TargetTaskConcurrent int
	// targetsConcurrent 记录 WithTargetsConcurrent / NewMultiTargetBruteUtil
	// 设置的目标级并发上限（供流式调度器映射全局并发）。
	targetsConcurrent int

	targetsSwg *utils.SizedWaitGroup

	targetList     *list.List
	targetListLock sync.Mutex

	delayer *utils.DelayWaiter

	// 爆破任务的 callbacks
	callback BruteCallback

	// 每一个执行结束的结果回掉
	resultCallback BruteItemResultCallback

	// 这个选项标志着，如果遇到了 Ok，则停止对当前目标的爆破
	OkToStop bool

	// 完成阈值，这是一个整型
	// 在爆破过程中会统计任务 Finished 的数量
	// 一旦任务执行给的结果 Finished 的数量达到这个参数设置的值
	// 马上结束对当前这个目标的爆破
	FinishingThreshold int

	// OnlyNeedPassword 标志着这次爆破只需要密码进行爆破
	OnlyNeedPassword bool

	//
	beforeBruteCallback func(string) bool
}

func (b *BruteUtil) SetResultCallback(cb BruteItemResultCallback) {
	b.resultCallback = cb
}

type BruteItemResult struct {
	// ProbeResult optionally preserves a protocol's structured outcome. It must
	// contain no credentials or raw server messages. Legacy flags remain valid.
	ProbeResult *core.Result
	// 爆破类型
	Type string

	// 标志着爆破成功
	Ok bool

	// 标志着完成爆破/因为协议不对，或者是网络验证错误，等
	Finished bool

	// 标志着该用户名有问题，不应该再使用这个用户名
	UserEliminated bool

	// 该爆破只需要密码，不需要用户名
	OnlyNeedPassword bool

	// 爆破的目标
	Target string

	// 爆破的用户名与密码
	Username string
	Password string

	// 爆破结果的 banner 依据，额外信息
	ExtraInfo []byte

	// 账户锁定信号：协议层识别到"因连续失败被锁定"的明确特征时置位，
	// 调度器将按锁定预算短路该目标，避免持续撞击延长锁定期。
	// （真实 telnet 设备语料：Protection of brute force attack!!
	// Lockout remaining: TELNET[ppp0] N seconds）
	AccountLocked bool
}

// String 返回脱敏表示：密码只保留不可逆摘要，绝不输出明文。
func (r *BruteItemResult) String() string {
	result := "FAIL"
	if r.Ok {
		result = "OK"
	}
	return fmt.Sprintf("[%v]: %v://%v:%s@%v", result, r.Type, r.Username, RedactPassword(r.Password), r.Target)
}

func (r *BruteItemResult) Show() {
	println(r.String())
}

type (
	BruteCallback           func(item *BruteItem) *BruteItemResult
	BruteItemResultCallback func(b *BruteItemResult)
)

func NewMultiTargetBruteUtil(targetsConcurrent, minDelay, maxDelay int, callback BruteCallback) (*BruteUtil, error) {
	delayer, err := utils.NewDelayWaiter(int32(minDelay), int32(maxDelay))
	if err != nil {
		return nil, fmt.Errorf("create delayer failed: %s", err)
	}
	// first is 0 delay
	delayer.Wait()
	return &BruteUtil{
		TargetTaskConcurrent: 1,
		targetsConcurrent:    targetsConcurrent,
		targetList:           list.New(),
		targetsSwg:           utils.NewSizedWaitGroup(targetsConcurrent),
		callback:             callback,
		delayer:              delayer,
	}, nil
}

func (b *BruteUtil) Feed(item *BruteItem) {
	process, err := b.GetProcessingByTarget(item.Target)
	if err != nil {
		// new target
		swg := utils.NewSizedWaitGroup(b.TargetTaskConcurrent)
		process = &targetProcessing{
			Target: item.Target,
			Swg:    swg,
		}
		b.targetList.PushBack(item.Target)
		b.processes.Store(item.Target, process)
	}

	process.Items = append(process.Items, item)
}

func (b *BruteUtil) GetProcessingByTarget(target string) (*targetProcessing, error) {
	if raw, ok := b.processes.Load(target); ok {
		return raw.(*targetProcessing), nil
	} else {
		return nil, errors.New("no such target")
	}
}

func (b *BruteUtil) GetAllTargetsProcessing() []*targetProcessing {
	var ct []*targetProcessing
	b.processes.Range(func(key, value interface{}) bool {
		p := value.(*targetProcessing)
		ct = append(ct, p)
		return true
	})
	return ct
}

func (b *BruteUtil) RemoteProcessingByTarget(target string) {
	b.processes.Delete(target)
}

func (b *BruteUtil) Run() error {
	return b.run(context.Background())
}

func (b *BruteUtil) RunWithContext(ctx context.Context) error {
	return b.run(ctx)
}

func (b *BruteUtil) run(ctx context.Context) error {
	if err := b.oracleConfig.Validate(); err != nil {
		return err
	}
	ctx = withOracleServiceCache(ctx)
	defer func() {
		b.targetsSwg.Wait()
		b.releaseCompletedInputs()
	}()

	for {
		target, queued, err := b.popFirstTarget()
		if err != nil {
			log.Info("finished popping target from target list")
			break
		}

		if target == "" {
			continue
		}

		// context cancel
		if err := ctx.Err(); err != nil {
			b.processes.CompareAndDelete(target, queued)
			log.Info("context canceled")
			return errors.New("user canceled")
		}

		err = b.targetsSwg.AddWithContext(ctx)
		if err != nil {
			// The dequeued entry has no worker to retire it.
			b.processes.CompareAndDelete(target, queued)
			break
		}

		go func(t string) {
			defer b.targetsSwg.Done()
			defer func() {
				if recover() != nil {
					log.Errorf("brute target handler panic\nstack:\n%s", debug.Stack())
				}
			}()
			log.Infof("start processing for target: %s", t)

			err := b.startProcessingTarget(t, ctx)
			if err != nil {
				log.Errorf("start processing brute target failed: %s", err)
			}
		}(target)
	}
	return nil
}

// Keep completion status available after Run returns and release input references.
func (b *BruteUtil) releaseCompletedInputs() {
	b.processes.Range(func(target, raw any) bool {
		record := raw.(*targetProcessing)
		if record.completed.Load() {
			status := &targetProcessing{
				Target:   record.Target,
				Swg:      record.Swg,
				count:    atomic.LoadInt32(&record.count),
				Finished: true,
			}
			b.processes.CompareAndSwap(target, record, status)
		}
		return true
	})
}

// The wait group identifies the same target entry across a status replacement.
func (b *BruteUtil) expireCompletedTarget(target string, waiter *utils.SizedWaitGroup) {
	for {
		record, err := b.GetProcessingByTarget(target)
		if err != nil || record.Swg != waiter {
			return
		}
		if b.processes.CompareAndDelete(target, record) {
			return
		}
	}
}

func (b *BruteUtil) startProcessingTarget(target string, parentCtx context.Context) error {
	currCtx, cancel := context.WithCancel(parentCtx)
	defer cancel()

	process, err := b.GetProcessingByTarget(target)
	if err != nil {
		return fmt.Errorf("start processing target failed: %s", err)
	}
	defer func() {
		process.Swg.Wait()
		process.Finish()
		process.completed.Store(true)
		waiter := process.Swg
		go func() {
			<-time.NewTimer(5 * time.Second).C
			b.expireCompletedTarget(target, waiter)
		}()
	}()

	var (
		finishedCount int32 = 0
		// finished               = utils.NewBool(false)
		onlyNeedPassword = utils.NewBool(b.OnlyNeedPassword)
		eliminatedUsers  = sync.Map{}
		usedPassword     = sync.Map{}
	)

	// 做爆破前的检查，检查目标合理性，如果不合理，马上结束
	// 通常包含如下部分：
	//    1. 检查目标合理性
	//    2. 检查目标指纹
	if b.beforeBruteCallback != nil {
		if !b.beforeBruteCallback(target) {
			return fmt.Errorf("pre-checking target[%s] failed", target)
		}
	}

	for _, i := range process.Items {
		// 将上下文传递给子任务
		i.Context = currCtx
		if i.OracleConfig == nil {
			i.OracleConfig = b.oracleConfig
		}
		if err := currCtx.Err(); err != nil {
			return errors.New("context canceled")
		}

		// 计算子任务要求退出爆破次数
		if atomic.LoadInt32(&finishedCount) >= int32(b.FinishingThreshold) && b.FinishingThreshold != 0 {
			break
		}

		// 如果该爆破只要求密码不要求用户名
		if onlyNeedPassword.IsSet() {
			if _, ok := usedPassword.Load(i.Password); ok {
				// 如果这个密码已经被用过了，就马上进入下一组
				continue
			}
		}
		usedPassword.Store(i.Password, 1) // should make record anyway

		err := process.Swg.AddWithContext(currCtx)
		if err != nil {
			return nil
		}

		i := i
		go func(item *BruteItem) {
			defer func() {
				atomic.AddInt32(&process.count, 1)
				process.Swg.Done()
			}()

			// 检查 context 是否已经被取消
			if err := currCtx.Err(); err != nil {
				return
			}

			// 废弃的用户名
			if _, ok := eliminatedUsers.Load(item.Username); ok {
				// 如果该用户名是被丢弃的，则应该直接不启动该任务的爆破
				return
			}

			// 执行爆破函数
			var result *BruteItemResult

			func() {
				defer func() {
					if recover() != nil {
						result = reportBruteItemPanic(item)
					}
				}()
				retResult := b.callback(item)
				if retResult != nil {
					result = retResult
				}
			}()
			if result == nil {
				return
			}

			if b.resultCallback != nil {
				func() {
					defer func() {
						if recover() != nil {
							log.Errorf("brute result callback panic\nstack:\n%s", debug.Stack())
						}
					}()
					b.resultCallback(result)
				}()
			}

			// 是否遇到了爆破成功的情况？
			if result.Ok && b.OkToStop {
				// finished.Set()
				cancel()
			}

			// 是否当前结果是完成？
			if result.Finished {
				atomic.AddInt32(&finishedCount, 1)
			}

			// 是否有结果发现这个目标是只需要密码的
			if result.OnlyNeedPassword {
				onlyNeedPassword.Set()
			}

			// 确定当前用户名已经是废掉的用户名，对当前目标不再使用当前这个用户名
			if result.UserEliminated {
				eliminatedUsers.Store(item.Username, 1)
			}
			// The caller can interrupt the post-result wait by cancelling the job.
			b.delayer.WaitWithContext(parentCtx)
		}(i)
	}

	log.Infof("finished handling target: %s", target)
	return nil
}

func (b *BruteUtil) popFirstTarget() (string, *targetProcessing, error) {
	b.targetListLock.Lock()
	defer b.targetListLock.Unlock()

	e := b.targetList.Front()
	if e == nil {
		return "", nil, errors.New("emtpy targets")
	}

	defer func() {
		_ = b.targetList.Remove(e)
	}()

	target := e.Value.(string)
	processing, _ := b.GetProcessingByTarget(target)
	return target, processing, nil
}

// 使用更合理的接口来构建 BruteUtil

type OptionsAction func(util *BruteUtil)

// 这个选项控制整体的目标并发 默认值为 200
func WithTargetsConcurrent(targetsConcurrent int) OptionsAction {
	return func(util *BruteUtil) {
		util.targetsSwg = utils.NewSizedWaitGroup(targetsConcurrent)
		util.targetsConcurrent = targetsConcurrent
	}
}

// 这个选项来控制每个目标最多同时执行多少个爆破任务，默认为 1
func WithTargetTasksConcurrent(targetTasksConcurrent int) OptionsAction {
	return func(util *BruteUtil) {
		util.TargetTaskConcurrent = targetTasksConcurrent
	}
}

// 这个选项来控制设置 Delayer
func WithDelayerWaiter(minDelay, maxDelay int) (OptionsAction, error) {
	dlr, err := utils.NewDelayWaiter(int32(minDelay), int32(maxDelay))
	if err != nil {
		return nil, fmt.Errorf("delay waiter build failed: %s", err)
	}
	return func(util *BruteUtil) {
		util.delayer = dlr
	}, nil
}

// 设置爆破任务
func WithBruteCallback(callback BruteCallback) OptionsAction {
	return func(util *BruteUtil) {
		util.callback = callback
	}
}

// 设置结果回调
func WithResultCallback(callback BruteItemResultCallback) OptionsAction {
	return func(util *BruteUtil) {
		util.resultCallback = callback
	}
}

// 设置 OkToStop 选项
func WithOkToStop(t bool) OptionsAction {
	return func(util *BruteUtil) {
		util.OkToStop = t
	}
}

// 设置阈值
func WithFinishingThreshold(t int) OptionsAction {
	return func(util *BruteUtil) {
		util.FinishingThreshold = t
	}
}

// 设置只需要密码爆破
func WithOnlyNeedPassword(t bool) OptionsAction {
	return func(util *BruteUtil) {
		util.OnlyNeedPassword = t
	}
}

// 设置爆破预检查函数
func WithBeforeBruteCallback(c func(string) bool) OptionsAction {
	return func(util *BruteUtil) {
		util.beforeBruteCallback = c
	}
}

func NewMultiTargetBruteUtilEx(options ...OptionsAction) (*BruteUtil, error) {
	delayer, err := utils.NewDelayWaiter(0, 0)
	if err != nil {
		return nil, fmt.Errorf("init delay waiter failed: %s", err)
	}

	bu := &BruteUtil{
		TargetTaskConcurrent: 1,
		targetsConcurrent:    200,
		targetsSwg:           utils.NewSizedWaitGroup(200),
		OkToStop:             false,
		FinishingThreshold:   0,
		OnlyNeedPassword:     false,
		delayer:              delayer,
		targetList:           list.New(),
	}

	for _, option := range options {
		option(bu)
	}

	if bu.callback == nil {
		return nil, errors.New("callback is not set")
	}
	return bu, nil
}

func BruteItemStreamWithContext(ctx context.Context, typeStr string, target []string, users []string, pass []string) (chan *BruteItem, error) {
	mixerIns, err := mixer.NewMixer(target, pass, users)
	if err != nil {
		return nil, utils.Errorf("create target/user/password mixer failed: %s", err)
	}

	ch := make(chan *BruteItem)
	go func() {
		defer close(ch)

		for {
			result := mixerIns.Value()
			select {
			case ch <- &BruteItem{
				Type:     typeStr,
				Target:   result[0],
				Password: result[1],
				Username: result[2],
			}:
			case <-ctx.Done():
				return
			}
			if err := mixerIns.Next(); err != nil {
				return
			}
		}
	}()
	return ch, nil
}

func FileOrMutateTemplateForStrings(divider string, t ...string) []string {
	var r []string
	for _, item := range t {
		r = append(r, FileOrMutateTemplate(item, divider)...)
	}
	return r
}

func FileOrMutateTemplate(t string, divider string) []string {
	targetList := FileToDictList(t)

	if targetList == nil {
		for _, user := range utils.PrettifyListFromStringSplited(t, divider) {
			_l, err := mutate.QuickMutate(user, nil)
			if err != nil {
				continue
			}
			targetList = append(targetList, _l...)
		}
	}

	if targetList == nil {
		targetList = append(targetList, t)
	}
	return targetList
}

func FileToDictList(fileName string) []string {
	fd, err := ioutil.ReadFile(fileName)
	if err != nil {
		log.Error(err)
		return nil
	}
	scanner := bufio.NewScanner(bytes.NewBuffer(fd))
	scanner.Split(bufio.ScanLines)

	var lines []string
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		lines = append(lines, line)
	}
	return lines
}

func autoSetFinishedByConnectionError(err error, result *BruteItemResult) *BruteItemResult {
	switch true {
	case utils.IContains(err.Error(), "connect: connection refused"):
		fallthrough
	case utils.IContains(err.Error(), "no pg_hba.conf entry for host"):
		fallthrough
	case utils.IContains(err.Error(), "network unreachable"):
		fallthrough
	case utils.IContains(err.Error(), "network is unreachable"):
		fallthrough
	// case utils.IContains(err.Error(), "remote error: tls: access denied"):
	//	fallthrough
	case utils.IContains(err.Error(), "no reachable servers"):
		fallthrough
	case utils.IContains(err.Error(), "protocol error"):
		fallthrough
	case utils.IContains(err.Error(), "rdp tls handshake"):
		fallthrough
	case utils.IContains(err.Error(), "rdp x224"):
		fallthrough
	case utils.IContains(err.Error(), "i/o timeout"):
		result.Finished = true
		return result
	default:
		log.Error(err.Error())
		return result
	}
}
