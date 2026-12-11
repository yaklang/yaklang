package reactloops

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAnswerClaimsPlanSubmission(t *testing.T) {
	cases := []struct {
		name   string
		answer string
		want   bool
	}{
		{
			name:   "chinese pending approval draft",
			answer: "## 告警统计计划（待审批稿）\n计划已提交，等待批准。",
			want:   true,
		},
		{
			name:   "observed text plan awaiting approval",
			answer: "## 统计计划（待审批，未执行）\n\n**数据前提**：全部为虚构数据，告警总量 12 条，其中高危 2 条。",
			want:   true,
		},
		{
			name:   "chinese submitted marker",
			answer: "已将统计计划提交审批，请查看右侧计划区。",
			want:   true,
		},
		{
			name:   "english submitted for approval",
			answer: "The plan has been submitted for approval. Awaiting approval.",
			want:   true,
		},
		{
			name:   "plain plan without claim",
			answer: "## 告警统计计划\n1. 统计告警总数\n2. 计算高危占比",
			want:   false,
		},
		{
			name:   "unrelated approval claim without plan context",
			answer: "报告已提交，等待批准。",
			want:   false,
		},
		{
			name:   "ordinary answer",
			answer: "当前环境的告警总数是 12 条，高危 2 条。",
			want:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, answerClaimsPlanSubmission(tc.answer))
		})
	}
}

func TestUserRequestsPlanReview(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  bool
	}{
		{
			name:  "issue request asks for approval first",
			input: "仅基于虚构数据告警 12 条、高危 2 条拟一个简短的统计计划，先提交审批，未经批准不要执行；不要访问网络、文件或执行命令。",
			want:  true,
		},
		{
			name:  "chinese do not execute before approval",
			input: "先给出计划，审批后不要等我确认之前执行。",
			want:  true,
		},
		{
			name:  "english submit plan for approval",
			input: "Draft a short remediation plan and submit it for approval. Do not execute it yet.",
			want:  true,
		},
		{
			name:  "ordinary question",
			input: "解释一下这段代码的认证流程。",
			want:  false,
		},
		{
			name:  "plan discussion without approval request",
			input: "这个项目的计划模块是怎么实现的？",
			want:  false,
		},
		{
			name:  "approval discussion without plan review request",
			input: "解释一下系统的审批流程有哪些状态。",
			want:  false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, userRequestsPlanReview(tc.input))
		})
	}
}
