package dingtalk

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/notify"
)

func TestReviewCallback(t *testing.T) {
	for _, tc := range []struct{ name, user, params, want string }{
		{"approve", "staff", `{"form":{"decision":"continue"}}`, "continue"},
		{"stop", "staff", `{"form":"{\"decision\":{\"value\":\"stop\"}}"}`, "stop"},
		{"cancel", "staff", `{"user_cancel":"true"}`, "stop"},
		{"invalid cancel", "staff", `{"user_cancel":1,"form":{"decision":"continue"}}`, ""},
		{"empty", "staff", `{"form":{}}`, ""},
		{"unknown", "staff", `{"form":{"decision":"always"}}`, ""},
		{"untrusted operator", "", `{"form":{"decision":"continue"},"userId":"staff"}`, ""},
		{"form editing", "staff", `{"form":"form_update"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := map[string]any{"userId": tc.user, "outTrackId": "yak_review_id", "content": "{}", "value": `{"cardPrivateData":{"actionIds":["q_1"],"params":` + tc.params + `}}`}
			data, _ := json.Marshal(payload)
			df := dataFrame{Type: "CALLBACK", Data: string(data)}
			df.Headers.Topic = topicCardCallback
			df.Headers.MessageID = "callback_id"
			ack := df.ackResponse()
			if ack.Headers.MessageID != "callback_id" || ack.Data != `{"success":true}` {
				t.Fatal("bad card ACK")
			}
			raw, _ := json.Marshal(df)
			var got string
			(&Client{}).handleStreamMessage(raw, nil, func(msg *notify.InboundMessage) {
				cb := msg.ReplyContext.(ReviewCallback)
				if !msg.IsCardAction || msg.SenderID != "staff" || cb.TrackID != "yak_review_id" || cb.QuestionID != "q_1" {
					t.Fatal("invalid callback routing")
				}
				got = cb.Decision
			})
			if got != tc.want {
				t.Fatalf("decision=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestCardDeliveryRejectsBusinessFailures(t *testing.T) {
	for _, body := range []string{`{"success": false}`, `{"result":[{"success":false}]}`, `{"result":{"deliverResults":[{"success":false}]}}`, `{"code":"Forbidden","message":"private"}`, `{"result":false}`} {
		if err := func() error {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "accessToken") {
					io.WriteString(w, `{"accessToken":"token","expireIn":7200}`)
					return
				}
				if r.Header.Get("x-acs-dingtalk-access-token") != "token" {
					t.Error("missing access token")
				}
				var data map[string]any
				json.NewDecoder(r.Body).Decode(&data)
				if data["openSpaceId"] != "dtv1.card//IM_GROUP.cid" || data["imGroupOpenDeliverModel"] == nil || data["callbackType"] != "STREAM" {
					t.Error("wrong group target")
				}
				io.WriteString(w, body)
			}))
			defer srv.Close()
			client := New(notify.WithAppID("app"), notify.WithAppSecret("secret"), notify.WithBaseURL(srv.URL))
			target := CardTargetFromReply(`{"IsGroup":true,"ConversationID":"cid","SenderStaffID":"staff"}`)
			return client.SendReviewCard(context.Background(), target, NewReviewID(), "q", "confirm", "text")
		}(); err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("invalid failure handling: %v", err)
		}
	}
}

func TestDingTalkV2CallbackIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, user, token, inner string
		want                     bool
	}{
		{"direct", "staff", "yak_token", "yak_token", true},
		{"request", "staff", "request", "yak_token", true},
		{"conflicting", "staff", "yak_token", "yak_other", false},
		{"no actor", "", "yak_token", "yak_token", false},
		{"foreign", "staff", "delete", "yak_token", false},
		{"missing", "staff", "request", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params, _ := json.Marshal(map[string]string{"buttonId": tc.inner, "userId": "fake", "command": "/new"})
			private, _ := json.Marshal(map[string]any{"actionIds": []string{tc.token}, "params": string(params)})
			payload, _ := json.Marshal(map[string]any{"userId": tc.user, "corpId": "corp", "outTrackId": "yak_v2_card", "value": map[string]any{"cardPrivateData": string(private)}})
			msg := parseCardCallback(string(payload))
			if (msg != nil) != tc.want {
				t.Fatalf("valid=%v, want %v", msg != nil, tc.want)
			}
			if msg != nil {
				cb := msg.ReplyContext.(ButtonCallback)
				if msg.SenderID != "staff" || !msg.IsCardAction || cb.TrackID != "yak_v2_card" || cb.ButtonID != "yak_token" || cb.CorpID != "corp" || msg.Text != "" {
					t.Fatal("callback used untrusted actor or command")
				}
			}
		})
	}
}

func TestDingTalkV2Markdown(t *testing.T) {
	body := strings.Repeat("钉钉🗂", 1500) + "\n" + strings.Repeat("abc", 2600)
	var raw strings.Builder
	for _, b := range V2Markdown(body) {
		if len(b.Markdown) > 5800 || !utf8.ValidString(b.Markdown) || b.Type != 0 || len(b.Buttons) > 0 {
			t.Fatal("invalid V2 markdown block")
		}
		raw.WriteString(b.Markdown)
	}
	if raw.String() != body {
		t.Fatal("truncated V2 answer")
	}
}
