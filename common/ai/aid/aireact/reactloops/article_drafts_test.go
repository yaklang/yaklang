package reactloops

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiskillloader"
	"github.com/yaklang/yaklang/common/utils/filesys"
)

func TestArticleDraftSkillRouting(t *testing.T) {
	const name = "ytray-article-drafts"
	for _, tc := range []struct {
		request  string
		disabled bool
		want     bool
	}{
		{"我登录了 CSDN 和头条号，把投稿目录里的文章和配图排好版存成草稿，先别发布", false, true},
		{"我登录 csdn 和头条号，你帮我处理投稿路径下的文章吧，不要发布，等我先看看效果", false, true},
		{"我登录了头条号，帮我把投稿目录里的文章排好，先别发布", false, true},
		{"帮我把这篇文章直接发布到 CSDN", false, false},
		{"用 YTray 帮我把 note.md 存成草稿", false, true},
		{"去头条号存图文草稿", false, true},
		{"我登录了新站点，帮我处理投稿目录里的文章，不要发布", false, true},
		{"在示例站新建一篇图文草稿", false, true},
		{"去新站点存图文草稿", false, true},
		{"写一篇介绍新平台的文章草稿保存在本地", false, false},
		{"帮我打开 CSDN", false, false},
		{"不用 YTray，帮我把 CSDN 文章草稿另存为本地文件", false, false},
		{"写一篇文章草稿保存在本地", false, false},
		{"写一篇介绍 YTray 的文章草稿保存在本地", false, false},
		{"在当前目录下新建一篇文章草稿", false, false},
		{"帮我看 CSDN 草稿箱里的数量", false, false},
		{"用 YTray 存图文草稿", true, false},
	} {
		t.Run(tc.request, func(t *testing.T) {
			vfs := filesys.NewVirtualFs()
			flags := ""
			if tc.disabled {
				flags = "disable-model-invocation: true\n"
			}
			vfs.AddFile(name+"/SKILL.md", "---\nname: "+name+"\ndescription: test draft workflow\n"+flags+"---\n# Draft")
			loader, err := aiskillloader.NewAutoSkillLoader(aiskillloader.WithAutoLoad_FileSystem(vfs))
			require.NoError(t, err)
			mgr := aiskillloader.NewSkillsContextManager(loader)
			cfg := aicommon.NewConfig(context.Background(), aicommon.WithSkillLoader(loader))
			bindSkillsManagerToTimeline(mgr, cfg)
			r := &ReActLoop{skillsContextManager: mgr}
			r.loadTaskSkill(tc.request)
			require.Equal(t, tc.want, mgr.IsAutoSkillLoadedAndUnfolded(name))
			first := mgr.RenderStable()
			r.loadTaskSkill(tc.request)
			require.Equal(t, first, mgr.RenderStable())
		})
	}
}
