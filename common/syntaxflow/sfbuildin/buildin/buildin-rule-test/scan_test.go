package buildin_rule

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/syntaxflow/sfbuildin"
	"github.com/yaklang/yaklang/common/syntaxflow/sfdb"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func TestBuiltinRulePackageHash(t *testing.T) {
	digest, err := filesys.CreateLocalFSHash("..", filesys.WithIncludeExts(".sf"))
	require.NoError(t, err)
	require.Equal(t, consts.ExistedSyntaxFlowEmbedFSHash, digest)
}

func TestTomcatFalsePositiveRuleFixes(t *testing.T) {
	files := []string{
		filepath.Join("..", "general", "cwe-798-hardcoded-credentials", "general-hardcode-credentials.sf"),
		filepath.Join("..", "java", "cwe-259-use-of-hard-coded-password", "java-weak-passwords-in-code.sf"),
		filepath.Join("..", "java", "cwe-89-sql-injection", "java-execute-query-string-add-out-of-control.sf"),
	}
	for _, f := range files {
		f := f
		t.Run(filepath.Base(f), func(t *testing.T) {
			raw, err := os.ReadFile(f)
			require.NoError(t, err)
			err = ssatest.EvaluateVerifyFilesystem(string(raw), t, true)
			require.NoError(t, err)
		})
	}
}

func TestGoWeakCryptoFalsePositiveRuleFixes(t *testing.T) {
	files := []string{
		filepath.Join("..", "golang", "cwe-327-weak-crypto", "source-go-md5-sum.sf"),
		filepath.Join("..", "golang", "cwe-327-weak-crypto", "source-go-sha1.sf"),
		filepath.Join("..", "golang", "cwe-327-weak-crypto", "go-des.sf"),
		filepath.Join("..", "golang", "cwe-327-weak-crypto", "go-rc4.sf"),
		filepath.Join("..", "golang", "cwe-327-weak-encryption", "golang-weak-hash-md5-sha1.sf"),
		filepath.Join("..", "golang", "cwe-327-weak-encryption", "golang-weak-encryption-cbc.sf"),
	}
	for _, f := range files {
		f := f
		t.Run(filepath.Base(f), func(t *testing.T) {
			raw, err := os.ReadFile(f)
			require.NoError(t, err)
			err = ssatest.EvaluateVerifyFilesystem(string(raw), t, true)
			require.NoError(t, err)
		})
	}
}

func TestSourceRuleFalsePositiveFixes(t *testing.T) {
	files := []string{
		filepath.Join("..", "general", "secrets", "secrets-username-password-uri.sf"),
		filepath.Join("..", "java", "cwe-295-certificate-validation", "java-hostname-verifier-true.sf"),
		filepath.Join("..", "java", "cwe-295-certificate-validation", "java-empty-trust-manager.sf"),
		filepath.Join("..", "java", "cwe-94-code-injection", "source-java-script-engine-eval.sf"),
		filepath.Join("..", "typescript", "cwe-79-xss", "ts-innerhtml.sf"),
		filepath.Join("..", "c", "cwe-319-cleartext", "c-cleartext-transmission.sf"),
		// C# JSON 注入：只匹配带 "key": 的 JSON 结构，排除异常消息/文案/版本号拼接
		filepath.Join("..", "csharp", "cwe-111-json-injection", "csharp-json-injection.sf"),
		// C# 日志拼接：只报非字面量操作数，排除纯常量折叠
		filepath.Join("..", "csharp", "cwe-117-log-forging", "source-csharp-log-concat.sf"),
		// C# Response.Redirect：剥离注释/cref/枚举文本
		filepath.Join("..", "csharp", "cwe-601-open-redirect", "source-csharp-response-redirect.sf"),
		filepath.Join("..", "bash", "unsafe-shell-expansion", "bash-unquoted-variable-expansion.sf"),
		filepath.Join("..", "bash", "unsafe-shell-expansion", "bash-unquoted-command-substitution.sf"),
		filepath.Join("..", "general", "insecure-api", "unquoted-variable-expansion-in-command.sf"),
		filepath.Join("..", "general", "insecure-api", "unquoted-command-substitution-in-command.sf"),
	}
	for _, f := range files {
		f := f
		t.Run(filepath.Base(f), func(t *testing.T) {
			raw, err := os.ReadFile(f)
			require.NoError(t, err)
			err = ssatest.EvaluateVerifyFilesystem(string(raw), t, true)
			require.NoError(t, err)
		})
	}
}

func TestBuiltinRuleOverMatchFixes(t *testing.T) {
	files := []string{
		// 内置函数/方法同名：只匹配内置调用，排除 model.eval / re.compile
		filepath.Join("..", "python", "cwe-94-code-injection", "struct-python-eval.sf"),
		filepath.Join("..", "python", "cwe-94-code-injection", "struct-python-compile.sf"),
		filepath.Join("..", "python", "cwe-94-code-injection", "source-python-eval.sf"),
		// 批量赋值：只匹配 *.objects.create/update
		filepath.Join("..", "python", "cwe-915-mass-assignment", "struct-python-model-create-request.sf"),
		// usedforsecurity=False 不计入弱哈希
		filepath.Join("..", "python", "cwe-327-weak-crypto", "struct-python-hashlib-md5.sf"),
		filepath.Join("..", "python", "cwe-327-weak-crypto", "struct-python-hashlib-sha1.sf"),
		// XXE 是待外部输入的 sink，按 middle 报告
		filepath.Join("..", "python", "cwe-611-xxe", "struct-python-xml-etree.sf"),
		filepath.Join("..", "python", "cwe-611-xxe", "source-python-xml-etree.sf"),
		// Thread.stop / GroovyShell.evaluate 需要真实接收者
		filepath.Join("..", "java", "cwe-382-stop-thread", "source-java-thread-stop.sf"),
		filepath.Join("..", "java", "cwe-382-stop-thread", "struct-java-thread-stop.sf"),
		filepath.Join("..", "java", "cwe-94-code-injection", "java-groovyshell-evaluate.sf"),
		// System.setProperty：接收者必须是 java.lang.System，排除局部 Properties/配置对象
		filepath.Join("..", "java", "cwe-15-setting-manipulation", "ssa-java-system-set-property.sf"),
		// 会话登出：signOut 是修复动作，不作为告警点
		filepath.Join("..", "java", "cwe-613-insufficient-session-expiration", "java-insufficient-session-expiration.sf"),
		// Class.forName：只报真实反射汇点，ClassLoader 文件路径/toString 不报
		filepath.Join("..", "java", "cwe-470-reflection-call-security", "java-reflection-for-class-unsafe.sf"),
		// Python redirect：url_for 站内路由视为安全
		filepath.Join("..", "python", "cwe-601-open-redirect", "python-redirect-request.sf"),
		// Python 批量赋值：排除 hashlib/headers/client_kwargs 的 update
		filepath.Join("..", "python", "cwe-915-mass-assignment", "python-mass-assignment.sf"),
		// Java 配置密码：只读 Spring 配置文件，排除 i18n/占位符
		filepath.Join("..", "java", "cwe-287-improper-authentication", "java-improper-password-config.sf"),
		// JSP EL：只报告请求可控作用域
		filepath.Join("..", "general", "insecure-api", "insecure-api-use-escapexml.sf"),
		filepath.Join("..", "general", "insecure-api", "insecure-api-use-jstl-escaping.sf"),
		// npm 版本范围是依赖卫生问题，不是 middle 漏洞
		filepath.Join("..", "general", "insecure-api", "insecure-api-package-dependencies-check.sf"),
		// 可维护性提示统一为 low
		filepath.Join("..", "general", "maintainability", "maintainability-bokeh-deprecated-apis.sf"),
		filepath.Join("..", "general", "maintainability", "maintainability-detect-gemini.sf"),
		filepath.Join("..", "general", "maintainability", "maintainability-detect-generic-ai-anthprop.sf"),
		filepath.Join("..", "general", "maintainability", "maintainability-detect-generic-ai-api.sf"),
		filepath.Join("..", "general", "maintainability", "maintainability-detect-generic-ai-gem.sf"),
		filepath.Join("..", "general", "maintainability", "maintainability-detect-generic-ai-oai.sf"),
		filepath.Join("..", "general", "maintainability", "maintainability-detect-huggingface.sf"),
		filepath.Join("..", "general", "maintainability", "maintainability-detect-tensorflow.sf"),
	}
	for _, f := range files {
		f := f
		t.Run(filepath.Base(f), func(t *testing.T) {
			raw, err := os.ReadFile(f)
			require.NoError(t, err)
			err = ssatest.EvaluateVerifyFilesystem(string(raw), t, true)
			require.NoError(t, err)
		})
	}
}

func TestVerifiedRule(t *testing.T) {
	yakit.InitialDatabase()
	err := sfbuildin.SyncEmbedRule()
	require.NoError(t, err)
	db := consts.GetGormProfileDatabase()
	db = db.Where("is_build_in_rule = ? ", true)
	failedRules := make([]string, 0)
	var failedMu sync.Mutex

	capture, err := utils.StartGoroutineLogCapture(os.Stdout, utils.WithGoroutineLogFailedOnly(true))
	require.NoError(t, err)
	bufferWriter := capture.Buffer
	t.Cleanup(func() {
		capture.Stop()
	})
	for rule := range sfdb.YieldSyntaxFlowRules(db, context.Background()) {
		// sfanalysis.TestBuiltinStructRules_VerifyFilesystem already runs the
		// entire struct corpus with strict POS/NEG checks. Keep the database
		// import above, but do not execute the same fixtures a second time.
		if rule.IsStructMode() {
			continue
		}
		caseName := strings.Join(append(strings.Split(rule.Tag, "|"), rule.RuleName), "/")
		f, err := sfvm.NewSyntaxFlowVirtualMachine().Compile(rule.Content)
		if err != nil {
			t.Fatalf("compile rule %s error: %s", rule.RuleName, err)
		}
		if len(f.VerifyFsInfo) == 0 {
			continue
		}
		success := t.Run(caseName, func(t *testing.T) {
			t.Parallel()
			buf, detach := bufferWriter.Attach()
			defer func() {
				bufferWriter.Flush(caseName, buf, t.Failed())
				detach()
			}()
			t.Log("Start to verify: " + rule.RuleName)
			// source/struct always run strict POS/NEG via sfanalysis mode defaults.
			// SSA keeps non-strict embedded verification until that corpus is tightened.
			compiled := f.GetRule()
			strict := compiled != nil && (compiled.IsSourceMode() || compiled.IsStructMode())
			// Selection already compiled this rule; keep its frame for execution.
			err := ssatest.EvaluateVerifyFilesystemWithFrame(f, t, strict)
			if err != nil {
				failedMu.Lock()
				failedRules = append(failedRules, caseName)
				failedMu.Unlock()
				t.Fatal(err)
			}
		})
		if !success {
			t.FailNow()
		}
	}
	for _, name := range failedRules {
		println(name)
	}
}

func TestVerify_DEBUG(t *testing.T) {
	// for i := 0; i < 30; i++ {
	if utils.InGithubActions() {
		t.SkipNow()
		return
	}
	yakit.InitialDatabase()
	err := sfbuildin.SyncEmbedRule()
	require.NoError(t, err)
	// ruleName := "golang 反射型跨站脚本攻击(gobee)"
	ruleName := "检测Golang XXE恶意文档引用"

	rule, err := sfdb.GetRulePure(ruleName)
	if err != nil {
		t.Skip(err)
	}

	f, err := sfvm.NewSyntaxFlowVirtualMachine().Debug(true).Compile(rule.Content)
	if err != nil {
		require.NoError(t, err)
	}
	if len(f.VerifyFsInfo) != 0 {
		t.Run(rule.RuleName, func(t *testing.T) {
			t.Parallel()
			t.Log("Start to verify: " + rule.RuleName)
			strict := rule.IsSourceMode() || rule.IsStructMode()
			// Selection already compiled this rule; keep its frame for execution.
			err := ssatest.EvaluateVerifyFilesystemWithFrame(f, t, strict)
			if err != nil {
				require.NoError(t, err)
			}
		})
	}
	// }
}

func TestBuildInRule_Verify_Negative_AlertMin(t *testing.T) {
	err := ssatest.EvaluateVerifyFilesystem(`
desc(
alert_min: '2',
language: yaklang,
'file://a.yak': <<<EOF
b = () => {
	a = 1;
}
EOF
)

a as $output;
check $output;
alert $output;

`, t, false)
	if err == nil {
		t.Fatal("expect error")
	}
}

func TestBuildInRule_Verify_Positive_AlertMin2(t *testing.T) {
	err := ssatest.EvaluateVerifyFilesystem(`
desc(
alert_min: 1,
language: yaklang,
'file://a.yak': <<<EOF
b = () => {
	a = 1;
}
EOF
)

a as $output;
check $output;
alert $output;

`, t, false)
	if err != nil {
		t.Fatal(err)
	}
}

func TestImport(t *testing.T) {
	_, err := sfdb.ImportRuleWithoutValid("test.sf", `
desc(
	level: "high",
	lang: "php",
)
$a #-> * as $param

alert $param for {"level": "high"}
`, true)
	require.NoError(t, err)
	rule, err := sfdb.GetRule("test.sf")
	require.NoError(t, err)
	var m map[string]*schema.SyntaxFlowDescInfo
	fmt.Println(rule.AlertDesc)
	err = json.Unmarshal(codec.AnyToBytes(rule.AlertDesc), &m)
	require.NoError(t, err)
	info, ok := m["param"]
	require.True(t, ok)
	require.True(t, info.Severity == schema.SFR_SEVERITY_HIGH)
	err = sfdb.DeleteRuleByRuleName("test.sf")
	require.NoError(t, err)
}

func TestJavaDependencies(t *testing.T) {
	code := `
__dependency__.*fastjson.version as $ver;
$ver?{version_in:(1.2.3,2.3.4]}  as $vulnVersion
alert $vulnVersion for {
	title:"存在fastjson 1.2.3-2.3.4漏洞",
};

desc(
lang: java,
'file://pom.xml': <<<CODE
<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0"
         xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
         xsi:schemaLocation="http://maven.apache.org/POM/4.0.0 http://maven.apache.org/xsd/maven-4.0.0.xsd">
    <modelVersion>4.0.0</modelVersion>

    <groupId>com.example</groupId>
    <artifactId>vulnerable-fastjson-app</artifactId>
    <version>1.0-SNAPSHOT</version>

    <dependencies>
        <!-- Fastjson dependency with known vulnerabilities -->
        <dependency>
            <groupId>com.alibaba</groupId>
            <artifactId>fastjson</artifactId>
            <!-- An example version with known vulnerabilities, make sure to check for specific vulnerable versions -->
            <version>1.2.24</version>
        </dependency>
    </dependencies>
</project>
CODE
)`
	err := ssatest.EvaluateVerifyFilesystem(code, t, false)
	if err != nil {
		t.Fatal(err)
	}
}

const DEBUGCODE = `
desc(
    title: "Check for suspected SQL statement concatenation and execution in database queries",
    title_zh: "检查疑似 SQL 语句拼接并执行到数据库查询的代码"
)

e"SELECT COUNT(*) FROM qrtz_cron_triggers"<show> as $a;
alert $a

/(?i)\w+sql/ as $b;
alert $b


desc(
lang: java,
"file://a.java": <<<FILE
package com.itstyle.quartz.service.impl;


@Service("jobService")
public class JobServiceImpl implements IJobService {

	@Autowired
	private DynamicQuery dynamicQuery;
    @Autowired
    private Scheduler scheduler;
	@Override
	public Result listQuartzEntity(QuartzEntity quartz,
			Integer pageNo, Integer pageSize) throws SchedulerException {
	    String countSql = "SELECT COUNT(*) FROM qrtz_cron_triggers";
        if(!StringUtils.isEmpty(quartz.getJobName())){
            countSql+=" AND job.JOB_NAME = "+quartz.getJobName();
        }
        Long totalCount = dynamicQuery.nativeQueryCount(countSql);
        PageBean<QuartzEntity> data = new PageBean<>();
        if(totalCount>0){
            StringBuffer nativeSql = new StringBuffer();
            nativeSql.append("SELECT job.JOB_NAME as jobName,job.JOB_GROUP as jobGroup,job.DESCRIPTION as description,job.JOB_CLASS_NAME as jobClassName,");
            nativeSql.append("cron.CRON_EXPRESSION as cronExpression,tri.TRIGGER_NAME as triggerName,tri.TRIGGER_STATE as triggerState,");
            nativeSql.append("job.JOB_NAME as oldJobName,job.JOB_GROUP as oldJobGroup ");
            nativeSql.append("FROM qrtz_job_details AS job ");
            nativeSql.append("LEFT JOIN qrtz_triggers AS tri ON job.JOB_NAME = tri.JOB_NAME  AND job.JOB_GROUP = tri.JOB_GROUP ");
            nativeSql.append("LEFT JOIN qrtz_cron_triggers AS cron ON cron.TRIGGER_NAME = tri.TRIGGER_NAME AND cron.TRIGGER_GROUP= tri.JOB_GROUP ");
            nativeSql.append("WHERE tri.TRIGGER_TYPE = 'CRON'");
            Object[] params = new  Object[]{};
            if(!StringUtils.isEmpty(quartz.getJobName())){
                nativeSql.append(" AND job.JOB_NAME = ?");
                params = new Object[]{quartz.getJobName()};
            }
            Pageable pageable = PageRequest.of(pageNo-1,pageSize);
            List<QuartzEntity> list = dynamicQuery.nativeQueryPagingList(QuartzEntity.class,pageable, nativeSql.toString(), params);
            for (QuartzEntity quartzEntity : list) {
                JobKey key = new JobKey(quartzEntity.getJobName(), quartzEntity.getJobGroup());
                JobDetail jobDetail = scheduler.getJobDetail(key);
                quartzEntity.setJobMethodName(jobDetail.getJobDataMap().getString("jobMethodName"));
            }
            data = new PageBean<>(list, totalCount);
        }
        return Result.ok(data);
	}

	@Override
	public Long listQuartzEntity(QuartzEntity quartz) {
		StringBuffer nativeSql = new StringBuffer();
		nativeSql.append("SELECT COUNT(*)");
		nativeSql.append("FROM qrtz_job_details AS job LEFT JOIN qrtz_triggers AS tri ON job.JOB_NAME = tri.JOB_NAME ");
		nativeSql.append("LEFT JOIN qrtz_cron_triggers AS cron ON cron.TRIGGER_NAME = tri.TRIGGER_NAME ");
		nativeSql.append("WHERE tri.TRIGGER_TYPE = 'CRON'");
		return dynamicQuery.nativeQueryCount(nativeSql.toString(), new Object[]{});
	}

    @Override
    @Transactional
    public void save(QuartzEntity quartz) throws Exception{
        //如果是修改  展示旧的 任务
        if(quartz.getOldJobGroup()!=null){
            JobKey key = new JobKey(quartz.getOldJobName(),quartz.getOldJobGroup());
            scheduler.deleteJob(key);
        }
        Class cls = Class.forName(quartz.getJobClassName()) ;
        cls.newInstance();
        //构建job信息
        JobDetail job = JobBuilder.newJob(cls).withIdentity(quartz.getJobName(),
                quartz.getJobGroup())
                .withDescription(quartz.getDescription()).build();
        job.getJobDataMap().put("jobMethodName", quartz.getJobMethodName());
        // 触发时间点
        CronScheduleBuilder cronScheduleBuilder = CronScheduleBuilder.cronSchedule(quartz.getCronExpression());
        Trigger trigger = TriggerBuilder.newTrigger().withIdentity("trigger"+quartz.getJobName(), quartz.getJobGroup())
                .startNow().withSchedule(cronScheduleBuilder).build();
        //交由Scheduler安排触发
        scheduler.scheduleJob(job, trigger);
    }
}
FILE,
)
`

func TestJavaDEBUG(t *testing.T) {
	if utils.InGithubActions() {
		return
	}
	err := ssatest.EvaluateVerifyFilesystem(DEBUGCODE, t, false)
	if err != nil {
		t.Fatal(err)
	}
}
