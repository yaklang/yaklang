package yakgrpc

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yaklang/yaklang/common/imcontrol"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type unexpectedIMAgent struct{}

func (unexpectedIMAgent) StartAIReAct(context.Context) (imcontrol.AIReActStream, error) {
	return nil, fmt.Errorf("unexpected agent startup")
}

// 钉钉的消息回调持有会话发送锁等待下载时，换绑不能阻塞保存、删除或其他平台管理。
func TestServer_IMBotChangesDuringAttachmentDownload(t *testing.T) {
	for _, operation := range []string{"disable", "delete"} {
		t.Run(operation, func(t *testing.T) {
			setupNotifyTestDB(t)
			downloading, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				switch req.URL.Path {
				case "/v1.0/gateway/connections/open":
					fmt.Fprintf(w, `{"endpoint":"ws://%s/ws","ticket":"test"}`, req.Host)
				case "/ws":
					u := websocket.Upgrader{}
					ws, err := u.Upgrade(w, req, nil)
					if err != nil {
						t.Error(err)
						return
					}
					defer ws.Close()
					err = ws.WriteJSON(map[string]any{
						"type":    "CALLBACK",
						"headers": map[string]string{"topic": "/v1.0/im/bot/messages/get", "messageId": "m"},
						"data":    `{"conversationType":"1","conversationId":"cid","senderStaffId":"owner","msgId":"m","msgtype":"picture","content":{"downloadCode":"delayed"}}`,
					})
					if err != nil {
						t.Error(err)
					}
					<-release
				case "/v1.0/oauth2/accessToken":
					io.WriteString(w, `{"accessToken":"test","expireIn":7200}`)
				case "/v1.0/robot/emotion/reply":
					io.WriteString(w, `{"success":true}`)
				case "/v1.0/robot/messageFiles/download":
					fmt.Fprintf(w, `{"downloadUrl":"http://%s/delayed"}`, req.Host)
				case "/delayed":
					close(downloading)
					<-release
					http.Error(w, "download failed", http.StatusForbidden)
				default:
					t.Errorf("unexpected request %s", req.URL.Path)
					http.NotFound(w, req)
				}
			}))
			defer srv.Close()
			defer unblock()

			ctx := context.Background()
			s := &Server{}
			bot := &ypb.IMBotConfig{Platform: "dingtalk", AppId: "app", AppSecret: "secret", BaseUrl: srv.URL, OwnerId: "owner", Enabled: true}
			if _, err := s.SaveIMBot(ctx, &ypb.SaveIMBotRequest{Bot: bot}); err != nil {
				t.Fatal(err)
			}
			s.imEngine = imcontrol.New(imcontrol.Config{})
			s.imEngine.SetAIBackend(unexpectedIMAgent{}, nil)
			if err := s.imEngine.Start(); err != nil {
				t.Fatal(err)
			}
			defer s.imEngine.Stop()
			select {
			case <-downloading:
			case <-time.After(5 * time.Second):
				t.Fatal("download did not start")
			}

			managed := make(chan error, 1)
			go func() {
				var err error
				if operation == "disable" {
					bot.Enabled = false
					_, err = s.SaveIMBot(ctx, &ypb.SaveIMBotRequest{Bot: bot})
				} else {
					_, err = s.DeleteIMBot(ctx, &ypb.DeleteIMBotRequest{Platform: "dingtalk"})
				}
				if err == nil {
					_, err = s.SaveIMBot(ctx, &ypb.SaveIMBotRequest{Bot: &ypb.IMBotConfig{Platform: "feishu", AppId: "other", AppSecret: "secret"}})
				}
				managed <- err
			}()
			select {
			case err := <-managed:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				unblock()
				<-managed
				t.Fatal("bot management waited for attachment download")
			}
			if len(s.imEngine.State().Sessions) != 0 {
				t.Fatal("old session still registered")
			}
			unblock()
		})
	}
}
