package yakgrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/yak/yaklib"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestStoredPortProjectionPreservesTextAndCPEs(t *testing.T) {
	port := &schema.Port{
		Host: "资产.example", Port: 443, Proto: "tcp", ServiceType: "web", State: "open",
		Fingerprint: "banner\x00\xff", Reason: "first\r\nsecond", HtmlTitle: "设备\uFFFD",
		CPE: "|plain||设备|item\x01|", TaskName: "inventory",
	}
	got := ToGrpcPort(port)
	require.Equal(t, port.Host, got.Host)
	require.Equal(t, port.Reason, got.Reason)
	require.Equal(t, `banner\x00\xff`, got.Fingerprint)
	require.Equal(t, utils.EscapeInvalidUTF8Byte([]byte(port.HtmlTitle)), got.HtmlTitle)
	require.Equal(t, []string{"", "plain", "", "设备", `item\x01`, ""}, got.CPE)
	require.Equal(t, []string{""}, ToGrpcPort(&schema.Port{}).CPE)
}

func TestQueryPortsSortValidation(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.Port{}).Error)
	for _, port := range []int{81, 83, 82} {
		require.NoError(t, db.Create(&schema.Port{
			Model: gorm.Model{UpdatedAt: time.Unix(int64(port), 0)}, Host: "inventory.example", Port: port, State: "open",
		}).Error)
	}
	server := &Server{projectDatabase: db}
	for _, all := range []bool{false, true} {
		t.Run(fmt.Sprintf("all=%t", all), func(t *testing.T) {
			query := func(by, order string) (*ypb.QueryPortsResponse, error) {
				return server.QueryPorts(context.Background(), &ypb.QueryPortsRequest{
					All: all, OrderBy: by, Order: order,
					Pagination: &ypb.Paging{Page: 1, Limit: 10, OrderBy: by, Order: order},
				})
			}
			for _, tc := range []struct {
				by, order string
				want      []int64
			}{
				{"", "", []int64{83, 82, 81}},
				{"port", "", []int64{81, 82, 83}},
				{"host asc, ports.port", "dEsC", []int64{83, 82, 81}},
				{"ports.from ASC, port", "asc", []int64{81, 82, 83}},
				{"port DESC", "", []int64{83, 82, 81}},
			} {
				res, err := query(tc.by, tc.order)
				require.NoError(t, err)
				var ports []int64
				for _, entry := range res.Data {
					ports = append(ports, entry.Port)
				}
				require.Equal(t, tc.want, ports)
			}
			for _, invalid := range [][2]string{{"missing_column", "asc"}, {"port", "sideways"}, {"port", "asc, host"}, {"host,,port", ""}, {"port asc", "desc"}} {
				res, err := query(invalid[0], invalid[1])
				require.Nil(t, res)
				require.ErrorContains(t, err, "port sort")
			}
		})
	}
}

func TestQueryAllPortsStopsOnCancellation(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.Port{}).Error)

	const total = 2050 // spans multiple pages in the port iterator
	require.NoError(t, db.Exec(`
		WITH RECURSIVE numbers(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM numbers WHERE n < ?)
		INSERT INTO ports (host, port, state) SELECT 'inventory.example', n, 'open' FROM numbers
	`, total).Error)
	fullFingerprint := strings.Repeat("stored-record-", 2048)
	require.NoError(t, db.Model(&schema.Port{}).Where("port = ?", total).UpdateColumn("fingerprint", fullFingerprint).Error)
	require.NoError(t, db.Create(&schema.Port{Host: "inventory.example", Port: total + 1, State: "closed"}).Error)
	server := &Server{projectDatabase: db}
	req := &ypb.QueryPortsRequest{All: true, OrderBy: "port", Order: "desc", Pagination: &ypb.Paging{Limit: 3}}
	t.Run("counts once and reads each page once", func(t *testing.T) {
		var counts, reads atomic.Int64
		db.Callback().RowQuery().After("gorm:row_query").Register("test:count_port_queries", func(scope *gorm.Scope) {
			if strings.Contains(strings.ToLower(scope.SQL), "count(") {
				counts.Add(1)
			}
		})
		db.Callback().Query().After("gorm:query").Register("test:count_port_pages", func(scope *gorm.Scope) {
			reads.Add(1)
		})
		t.Cleanup(func() {
			db.Callback().RowQuery().Remove("test:count_port_queries")
			db.Callback().Query().Remove("test:count_port_pages")
		})
		complete, err := server.QueryPorts(context.Background(), req)
		require.NoError(t, err)
		require.EqualValues(t, total, complete.Total)
		require.Len(t, complete.Data, total)
		require.EqualValues(t, total, complete.Data[0].Port)
		require.Equal(t, fullFingerprint, complete.Data[0].Fingerprint)
		require.EqualValues(t, 1, complete.Data[total-1].Port)
		require.Same(t, req.Pagination, complete.Pagination)
		require.EqualValues(t, 1, counts.Load())
		require.EqualValues(t, total/bizhelper.NewYieldModelConfig().Size+1, reads.Load())
	})

	t.Run("empty filtered result", func(t *testing.T) {
		reply, err := server.QueryPorts(context.Background(), &ypb.QueryPortsRequest{All: true, RuntimeId: "absent"})
		require.NoError(t, err)
		require.Zero(t, reply.Total)
		require.Nil(t, reply.Data)
	})

	t.Run("count fails", func(t *testing.T) {
		emptyDB, err := utils.CreateTempTestDatabaseInMemory()
		require.NoError(t, err)
		t.Cleanup(func() { _ = emptyDB.Close() })
		reply, err := (&Server{projectDatabase: emptyDB}).QueryPorts(context.Background(), req)
		require.Error(t, err)
		require.Nil(t, reply)
	})

	t.Run("second data page fails", func(t *testing.T) {
		readErr := errors.New("fixture port page read failed")
		var pages atomic.Int64
		db.Callback().Query().After("gorm:query").Register("test:fail_port_page", func(scope *gorm.Scope) {
			if rows, ok := scope.Value.(*[]*schema.Port); ok && len(*rows) > 1 && pages.Add(1) == 2 {
				scope.Err(readErr)
			}
		})
		t.Cleanup(func() { db.Callback().Query().Remove("test:fail_port_page") })
		reply, err := server.QueryPorts(context.Background(), req)
		require.ErrorIs(t, err, readErr)
		require.Nil(t, reply)
	})

	t.Run("already canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		reply, err := server.QueryPorts(ctx, req)
		require.ErrorIs(t, err, context.Canceled)
		require.Nil(t, reply)
	})

	t.Run("canceled while reading a page", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var pageRows atomic.Int64
		db.Callback().Query().After("gorm:query").Register("test:cancel_port_page", func(scope *gorm.Scope) {
			if rows, ok := scope.Value.(*[]*schema.Port); ok && len(*rows) > 1 {
				pageRows.Add(int64(len(*rows)))
				cancel()
			}
		})
		reply, err := server.QueryPorts(ctx, req)
		t.Logf("loaded %d of %d port rows in data pages", pageRows.Load(), total)
		require.ErrorIs(t, err, context.Canceled)
		require.Nil(t, reply)
		require.Positive(t, pageRows.Load())
		require.Less(t, pageRows.Load(), int64(total))
	})
}

func TestGRPCMUSTPASS_HTTPFuzzer_DeleteHistory(t *testing.T) {
	c, err := NewLocalClient()
	if err != nil {
		t.Fatal(err)
	}

	targetHost, targetPort := utils.DebugMockHTTPHandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Write([]byte("Hello"))
	})

	checkFuzzerTask := func(t *testing.T, ctx context.Context, fuzzerTabIndex string, wantNum int) {
		t.Helper()
		var queryFuzzerTaskRsp *ypb.HistoryHTTPFuzzerTasksResponse
		var err error
		err = utils.AttemptWithDelayFast(func() error {
			queryFuzzerTaskRsp, err = c.QueryHistoryHTTPFuzzerTaskEx(ctx, &ypb.QueryHistoryHTTPFuzzerTaskExParams{
				FuzzerTabIndex: fuzzerTabIndex,
				Pagination: &ypb.Paging{
					Page:  1,
					Limit: 10,
				},
			})
			if err != nil {
				return err
			}
			if int(queryFuzzerTaskRsp.Total) != wantNum {
				return utils.Errorf("want %d, got %d", wantNum, int(queryFuzzerTaskRsp.Total))
			}
			return nil
		})
		require.NoError(t, err)
		require.Equal(t, wantNum, int(queryFuzzerTaskRsp.Total))
	}

	checkFuzzerResponse := func(t *testing.T, ctx context.Context, taskID int64, wantNum int) {
		t.Helper()

		var queryFuzzerResponseRsp *ypb.QueryHTTPFuzzerResponseByTaskIdResponse
		var err error
		err = utils.AttemptWithDelayFast(func() error {
			queryFuzzerResponseRsp, err = c.QueryHTTPFuzzerResponseByTaskId(ctx, &ypb.QueryHTTPFuzzerResponseByTaskIdRequest{
				TaskId: taskID,
				Pagination: &ypb.Paging{
					Page:  1,
					Limit: 10,
				},
			})
			if err != nil {
				return err
			}
			if int(queryFuzzerResponseRsp.Total) != wantNum {
				return utils.Errorf("want %d, got %d", wantNum, int(queryFuzzerResponseRsp.Total))
			}
			return nil
		})

		require.NoError(t, err)
		require.Equal(t, wantNum, int(queryFuzzerResponseRsp.Total))
	}

	t.Run("id", func(t *testing.T) {
		fuzzerTabIndex := uuid.NewString()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		client, err := c.HTTPFuzzer(ctx, &ypb.FuzzerRequest{
			Request: `GET / HTTP/1.1
Host: ` + utils.HostPort(targetHost, targetPort) + `
`,
			FuzzerTabIndex: fuzzerTabIndex,
		})
		require.NoError(t, err)

		var taskID int64 = 0
		for {
			rsp, err := client.Recv()
			if err != nil {
				break
			}
			if taskID == 0 {
				taskID = rsp.GetTaskId()
			}
		}

		require.NotEqual(t, taskID, 0, "No Response")

		// before delete
		checkFuzzerTask(t, ctx, fuzzerTabIndex, 1)
		checkFuzzerResponse(t, ctx, taskID, 1)

		// delete
		c.DeleteHistoryHTTPFuzzerTask(ctx, &ypb.DeleteHistoryHTTPFuzzerTaskRequest{
			Id: int32(taskID),
		})
		// check
		checkFuzzerTask(t, ctx, fuzzerTabIndex, 0)
		checkFuzzerResponse(t, ctx, taskID, 0)
	})

	t.Run("fuzzer index", func(t *testing.T) {
		fuzzerTabIndex := uuid.NewString()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		client, err := c.HTTPFuzzer(ctx, &ypb.FuzzerRequest{
			Request: `GET /?c={{int(1-10)}} HTTP/1.1
Host: ` + utils.HostPort(targetHost, targetPort) + `
`,
			FuzzerTabIndex: fuzzerTabIndex,
			ForceFuzz:      true,
			Concurrent:     10,
		})
		require.NoError(t, err)

		var taskID int64 = 0
		for {
			rsp, err := client.Recv()
			if err != nil {
				break
			}
			if taskID == 0 {
				taskID = rsp.GetTaskId()
			}
		}

		require.NotEqual(t, taskID, 0, "No Response")

		// before delete
		checkFuzzerTask(t, ctx, fuzzerTabIndex, 1)
		checkFuzzerResponse(t, ctx, taskID, 10)

		// delete
		c.DeleteHistoryHTTPFuzzerTask(ctx, &ypb.DeleteHistoryHTTPFuzzerTaskRequest{
			WebFuzzerIndex: fuzzerTabIndex,
		})
		// check
		checkFuzzerTask(t, ctx, fuzzerTabIndex, 0)
		checkFuzzerResponse(t, ctx, taskID, 0)
	})
}

func TestSetTagForRisk(t *testing.T) {
	client, err := NewLocalClient()
	if err != nil {
		t.Fatal(err)
	}
	r := yakit.CreateRisk("http://127.0.0.1")
	err = yakit.SaveRisk(r)
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.SetTagForRisk(context.Background(), &ypb.SetTagForRiskRequest{
		Hash: r.Hash,
		Tags: []string{"误报, 忽略, 待处理"},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestQueryRiskTags(t *testing.T) {
	client, err := NewLocalClient()
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.QueryRiskTags(context.Background(), &ypb.Empty{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRiskFieldGroup(t *testing.T) {
	client, err := NewLocalClient()
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.RiskFieldGroup(context.Background(), &ypb.Empty{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestQueryRisks(t *testing.T) {
	testRuntimeId := uuid.New().String()
	randInt := rand.Intn(10) + 1
	for i := 0; i < randInt; i++ {
		err := yakit.SaveRisk(&schema.Risk{
			RuntimeId: testRuntimeId,
		})
		require.NoError(t, err)
	}
	defer func() {
		yakit.DeleteRisk(consts.GetGormProjectDatabase(), &ypb.QueryRisksRequest{
			RuntimeId: testRuntimeId,
		})
	}()
	client, err := NewLocalClient()
	require.NoError(t, err)
	res, err := client.QueryRisks(context.Background(), &ypb.QueryRisksRequest{
		RuntimeId: testRuntimeId,
	})
	require.NoError(t, err)
	require.Equal(t, int64(randInt), res.Total)
}

func TestQueryRisksWithRuntimeIds(t *testing.T) {
	testRuntimeId := uuid.New().String()
	testRuntimeId2 := uuid.New().String()
	randInt := rand.Intn(10) + 1
	for i := 0; i < randInt; i++ {
		err := yakit.SaveRisk(&schema.Risk{
			RuntimeId: testRuntimeId,
		})
		require.NoError(t, err)
	}

	for i := 0; i < randInt; i++ {
		err := yakit.SaveRisk(&schema.Risk{
			RuntimeId: testRuntimeId2,
		})
		require.NoError(t, err)
	}
	defer func() {
		yakit.DeleteRisk(consts.GetGormProjectDatabase(), &ypb.QueryRisksRequest{
			RuntimeId: testRuntimeId,
		})
		yakit.DeleteRisk(consts.GetGormProjectDatabase(), &ypb.QueryRisksRequest{
			RuntimeId: testRuntimeId2,
		})
	}()
	client, err := NewLocalClient()
	require.NoError(t, err)
	res, err := client.QueryRisks(context.Background(), &ypb.QueryRisksRequest{
		RuntimeIds: []string{testRuntimeId, testRuntimeId2},
	})
	require.NoError(t, err)
	require.Equal(t, int64(randInt)*2, res.Total)
}

func TestBatchSetRiskTags(t *testing.T) {
	db := consts.GetGormProjectDatabase()
	token := utils.RandStringBytes(5)

	risk := &schema.Risk{
		Title:    "test-risk-" + token,
		Severity: "high",
		RiskType: "ssrf",
	}
	require.NoError(t, yakit.SaveRisk(risk))
	defer yakit.DeleteRiskByID(db, int64(risk.ID))

	created, err := yakit.GetRiskByIDOrHash(db, 0, risk.Hash)
	require.NoError(t, err)
	assert.Nil(t, created.FixTime)

	var gotRiskReq struct {
		Hash            []string `json:"hash"`
		SetTags         []string `json:"setTags"`
		VerifierUid     string   `json:"verifierUid"`
		FixTime         int64    `json:"fixTime"`
		FixSuggestion   string   `json:"fixSuggestion"`
		TagReason       string   `json:"tagReason"`
		RiskTypeVerbose string   `json:"riskTypeVerbose"`
		SetSeverity     string   `json:"setSeverity"`
		SeverityScore   float64  `json:"severityScore"`
	}
	synced := make(chan struct{}, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/set/risk/tags", r.URL.Path)
		require.Equal(t, "test-token", r.Header.Get("Authorization"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotRiskReq))
		_, _ = w.Write([]byte(`{}`))
		synced <- struct{}{}
	}))
	defer ts.Close()
	oldBase := consts.GetOnlineBaseUrl()
	consts.SetOnlineBaseUrl(ts.URL)
	t.Cleanup(func() { consts.SetOnlineBaseUrl(oldBase) })

	server := &Server{}

	req := &ypb.BatchSetRiskTagsRequest{
		Hashes:          []string{risk.Hash},
		SetTags:         []string{"confirmed", "verified"},
		VerifierUid:     "123456",
		FixTime:         1757174400,
		FixSuggestion:   "upgrade dependency",
		TagReason:       "disposal done",
		RiskTypeVerbose: "ssrf-patched",
		SetSeverity:     "critical",
		SeverityScore:   9.5,
		Token:           "test-token",
	}

	resp, err := server.BatchSetRiskTags(context.Background(), req)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Greater(t, resp.UpdatedCount, int64(0))
	select {
	case <-synced:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for online sync")
	}

	assert.NotEmpty(t, gotRiskReq.Hash)
	assert.Contains(t, gotRiskReq.Hash, risk.Hash)
	assert.Equal(t, []string{"confirmed", "verified"}, gotRiskReq.SetTags)
	assert.Equal(t, "123456", gotRiskReq.VerifierUid)
	assert.Equal(t, "upgrade dependency", gotRiskReq.FixSuggestion)
	assert.Equal(t, "disposal done", gotRiskReq.TagReason)
	assert.Equal(t, "ssrf-patched", gotRiskReq.RiskTypeVerbose)
	assert.Equal(t, "critical", gotRiskReq.SetSeverity)
	assert.EqualValues(t, 1757174400, gotRiskReq.FixTime)
	assert.Equal(t, 9.5, gotRiskReq.SeverityScore)

	updated, err := yakit.GetRiskByIDOrHash(db, 0, risk.Hash)
	require.NoError(t, err)
	assert.Equal(t, "confirmed|verified", updated.Tags)
	assert.Equal(t, "123456", updated.VerifierUid)
	require.NotNil(t, updated.FixTime)
	assert.True(t, updated.FixTime.Equal(time.Unix(1757174400, 0)))
	assert.Equal(t, "upgrade dependency", updated.FixSuggestion)
	assert.Equal(t, "disposal done", updated.TagReason)
	assert.Equal(t, "ssrf-patched", updated.RiskTypeVerbose)
	assert.Equal(t, "critical", updated.Severity)
	assert.Equal(t, 9.5, updated.SeverityScore)
}

func TestRisksFromOnline(t *testing.T) {
	db := consts.GetGormProjectDatabase()
	token := utils.RandStringBytes(5)

	existingRisk := &schema.Risk{
		Title:    "existing-risk-" + token,
		Severity: "high",
		Tags:     "old-tag",
	}
	require.NoError(t, yakit.SaveRisk(existingRisk))
	defer yakit.DeleteRiskByID(db, int64(existingRisk.ID))

	newHash := "new-download-" + token

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/risk/download", r.URL.Path)
		require.Equal(t, "test-token", r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"pagemeta": map[string]any{"page": 1, "total": 2, "total_page": 1, "limit": 30},
			"data": []map[string]any{
				{
					"risk_hash":         existingRisk.Hash,
					"title":             existingRisk.Title,
					"tags":              "new-tag",
					"verifierUid":       "123456",
					"fixTime":           1757174400,
					"fixSuggestion":     "upgrade dependency",
					"tagReason":         "verified and fixed",
					"severity":          "critical",
					"risk_type_verbose": "ssrf-confirmed",
					"severityScore":     8.5,
				},
				{
					"risk_hash":     newHash,
					"title":         "downloaded-risk-" + token,
					"severity":      "medium",
					"tags":          "downloaded",
					"severityScore": 5.0,
				},
			},
		})
	}))
	defer ts.Close()
	oldBase := consts.GetOnlineBaseUrl()
	consts.SetOnlineBaseUrl(ts.URL)
	t.Cleanup(func() { consts.SetOnlineBaseUrl(oldBase) })

	client, err := NewLocalClient()
	require.NoError(t, err)

	stream, err := client.RisksFromOnline(context.Background(), &ypb.RisksFromOnlineRequest{
		Token: "test-token",
	})
	require.NoError(t, err)

	var progressLogs []string
	for {
		msg, err := stream.Recv()
		if err != nil {
			break
		}
		progressLogs = append(progressLogs, msg.Log)
	}

	foundUpdate := false
	foundInsert := false
	for _, logMsg := range progressLogs {
		if logMsg == "update ["+existingRisk.Hash+"] finished" {
			foundUpdate = true
		}
		if logMsg == "insert ["+newHash+"] finished" {
			foundInsert = true
		}
	}
	assert.True(t, foundUpdate, "should have updated existing risk")
	assert.True(t, foundInsert, "should have inserted new risk")

	updated, err := yakit.GetRiskByIDOrHash(db, 0, existingRisk.Hash)
	require.NoError(t, err)
	assert.Equal(t, "new-tag", updated.Tags)
	assert.Equal(t, "123456", updated.VerifierUid)
	require.NotNil(t, updated.FixTime)
	assert.True(t, updated.FixTime.Equal(time.Unix(1757174400, 0)))
	assert.Equal(t, "upgrade dependency", updated.FixSuggestion)
	assert.Equal(t, "verified and fixed", updated.TagReason)
	assert.Equal(t, "critical", updated.Severity)
	assert.Equal(t, "ssrf-confirmed", updated.RiskTypeVerbose)
	assert.Equal(t, 8.5, updated.SeverityScore)

	newRisk, err := yakit.GetRiskByIDOrHash(db, 0, newHash)
	require.NoError(t, err)
	assert.Equal(t, "downloaded-risk-"+token, newRisk.Title)
	assert.Equal(t, "medium", newRisk.Severity)
	assert.Equal(t, "downloaded", newRisk.Tags)
	assert.Equal(t, 5.0, newRisk.SeverityScore)
	assert.Nil(t, newRisk.FixTime)

	yakit.DeleteRiskByID(db, int64(newRisk.ID))
}

func TestUploadRiskToOnlineUsesSearchFilter(t *testing.T) {
	db := newOnlineTestDB(t, &schema.Risk{})
	match := &schema.Risk{Hash: "match-hash", Title: "alpha-risk", Severity: "high"}
	other := &schema.Risk{Hash: "other-hash", Title: "beta-risk", Severity: "low"}
	uploaded := &schema.Risk{Hash: "uploaded-hash", Title: "alpha-uploaded", Severity: "high", UploadOnline: true}
	require.NoError(t, db.Create(match).Error)
	require.NoError(t, db.Create(other).Error)
	require.NoError(t, db.Create(uploaded).Error)

	var mu sync.Mutex
	var got []string
	remote := &stubOnlineService{upload: func(ctx context.Context, token string, raw []byte, url string) error {
		assert.Equal(t, "test-token", token)
		assert.Equal(t, "api/risk/upload", url)
		var body yaklib.QueryUploadRiskOnlineRequest
		require.NoError(t, json.Unmarshal(raw, &body))
		assert.Equal(t, "demo", body.ProjectName)
		assert.Equal(t, "mod", body.ExternalModule)
		assert.Equal(t, "proj", body.ExternalProjectCode)
		var risks []schema.Risk
		require.NoError(t, json.Unmarshal(body.Content, &risks))
		mu.Lock()
		for _, risk := range risks {
			got = append(got, risk.Hash)
		}
		mu.Unlock()
		return nil
	}}
	server := &Server{projectDatabase: db, onlineClient: remote}

	resp, err := server.UploadRiskToOnlineBatch(context.Background(), &ypb.UploadRiskToOnlineBatchRequest{
		ToOnlineWhere: &ypb.UploadRiskToOnlineRequest{
			Token:               "test-token",
			ProjectName:         "demo",
			ExternalModule:      "mod",
			ExternalProjectCode: "proj",
		},
		UploadRisksWhere: &ypb.QueryRisksRequest{Search: "alpha", Severity: "high"},
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), resp.GetSuccessCount())
	assert.Equal(t, int64(0), resp.GetFailedCount())
	assert.Equal(t, []string{match.Hash}, got)

	var matched, skipped schema.Risk
	require.NoError(t, db.Where("hash = ?", match.Hash).First(&matched).Error)
	assert.True(t, matched.UploadOnline)
	require.NoError(t, db.Where("hash = ?", other.Hash).First(&skipped).Error)
	assert.False(t, skipped.UploadOnline)
}

func TestUploadRiskToOnline(t *testing.T) {
	t.Run("one failure does not stop the rest", func(t *testing.T) {
		db := newOnlineTestDB(t, &schema.Risk{})
		okRisk := &schema.Risk{Hash: "ok-hash", Title: "ok"}
		badRisk := &schema.Risk{Hash: "bad-hash", Title: "bad"}
		require.NoError(t, db.Create(okRisk).Error)
		require.NoError(t, db.Create(badRisk).Error)

		remote := &stubOnlineService{upload: func(ctx context.Context, token string, raw []byte, url string) error {
			var body yaklib.QueryUploadRiskOnlineRequest
			require.NoError(t, json.Unmarshal(raw, &body))
			var risks []schema.Risk
			require.NoError(t, json.Unmarshal(body.Content, &risks))
			require.Len(t, risks, 1)
			if risks[0].Hash == badRisk.Hash {
				return utils.Errorf("upload rejected")
			}
			return nil
		}}
		server := &Server{projectDatabase: db, onlineClient: remote}

		resp, err := server.UploadRiskToOnlineBatch(context.Background(), &ypb.UploadRiskToOnlineBatchRequest{
			ToOnlineWhere: &ypb.UploadRiskToOnlineRequest{Token: "test-token"},
		})
		require.NoError(t, err)
		assert.Equal(t, int64(1), resp.GetSuccessCount())
		assert.Equal(t, int64(1), resp.GetFailedCount())

		var uploadedRisk, rejectedRisk schema.Risk
		require.NoError(t, db.Where("hash = ?", okRisk.Hash).First(&uploadedRisk).Error)
		assert.True(t, uploadedRisk.UploadOnline)
		require.NoError(t, db.Where("hash = ?", badRisk.Hash).First(&rejectedRisk).Error)
		assert.False(t, rejectedRisk.UploadOnline)
	})

	t.Run("cancel keeps finished risks and stops the rest", func(t *testing.T) {
		db := newOnlineTestDB(t, &schema.Risk{})
		var risks []*schema.Risk
		for i := 0; i < riskUploadConcurrency+3; i++ {
			risk := &schema.Risk{Hash: fmt.Sprintf("cancel-%02d", i), Title: "cancel"}
			require.NoError(t, db.Create(risk).Error)
			risks = append(risks, risk)
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		release := make(chan struct{})
		started := make(chan struct{})
		var mu sync.Mutex
		var inflight, calls int
		remote := &stubOnlineService{upload: func(ctx context.Context, token string, raw []byte, url string) error {
			mu.Lock()
			calls++
			inflight++
			if inflight == riskUploadConcurrency {
				select {
				case <-started:
				default:
					close(started)
				}
			}
			mu.Unlock()
			<-release
			mu.Lock()
			inflight--
			mu.Unlock()
			return nil
		}}
		server := &Server{projectDatabase: db, onlineClient: remote}

		done := make(chan error, 1)
		go func() {
			_, err := server.UploadRiskToOnline(ctx, &ypb.UploadRiskToOnlineRequest{Token: "test-token"})
			done <- err
		}()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("upload did not reach concurrency")
		}
		cancel()
		close(release)
		select {
		case err := <-done:
			require.Error(t, err)
		case <-time.After(5 * time.Second):
			t.Fatal("upload did not finish")
		}
		mu.Lock()
		assert.Equal(t, riskUploadConcurrency, calls)
		mu.Unlock()

		for i, risk := range risks {
			var stored schema.Risk
			require.NoError(t, db.Where("hash = ?", risk.Hash).First(&stored).Error)
			if i < riskUploadConcurrency {
				assert.True(t, stored.UploadOnline)
			} else {
				assert.False(t, stored.UploadOnline)
			}
		}
	})

	t.Run("busy is counted and the rest still uploads", func(t *testing.T) {
		db := newOnlineTestDB(t, &schema.Risk{})
		for i := 0; i < 2; i++ {
			risk := &schema.Risk{Hash: fmt.Sprintf("busy-%02d", i), Title: "busy"}
			require.NoError(t, db.Create(risk).Error)
		}
		okRisk := &schema.Risk{Hash: "after-busy", Title: "ok"}
		require.NoError(t, db.Create(okRisk).Error)

		var mu sync.Mutex
		calls := 0
		remote := &stubOnlineService{upload: func(ctx context.Context, token string, raw []byte, url string) error {
			mu.Lock()
			calls++
			mu.Unlock()
			var body yaklib.QueryUploadRiskOnlineRequest
			require.NoError(t, json.Unmarshal(raw, &body))
			var risks []schema.Risk
			require.NoError(t, json.Unmarshal(body.Content, &risks))
			require.Len(t, risks, 1)
			if risks[0].Title == "busy" {
				return utils.Errorf("上传繁忙，请稍后重试")
			}
			return nil
		}}
		server := &Server{projectDatabase: db, onlineClient: remote}

		resp, err := server.UploadRiskToOnlineBatch(context.Background(), &ypb.UploadRiskToOnlineBatchRequest{
			ToOnlineWhere: &ypb.UploadRiskToOnlineRequest{Token: "test-token"},
		})
		require.NoError(t, err)
		assert.Equal(t, 3, calls)
		assert.Equal(t, int64(1), resp.GetSuccessCount())
		assert.Equal(t, int64(2), resp.GetFailedCount())

		var stored schema.Risk
		require.NoError(t, db.Where("hash = ?", okRisk.Hash).First(&stored).Error)
		assert.True(t, stored.UploadOnline)
		var busyRisk schema.Risk
		require.NoError(t, db.Where("hash = ?", "busy-00").First(&busyRisk).Error)
		assert.False(t, busyRisk.UploadOnline)
	})

	t.Run("each risk uploads on its own", func(t *testing.T) {
		db := newOnlineTestDB(t, &schema.Risk{})
		first := &schema.Risk{Hash: "split-a", Title: "a"}
		second := &schema.Risk{Hash: "split-b", Title: "b"}
		require.NoError(t, db.Create(first).Error)
		require.NoError(t, db.Create(second).Error)

		var mu sync.Mutex
		calls := 0
		remote := &stubOnlineService{upload: func(ctx context.Context, token string, raw []byte, url string) error {
			var body yaklib.QueryUploadRiskOnlineRequest
			require.NoError(t, json.Unmarshal(raw, &body))
			var risks []schema.Risk
			require.NoError(t, json.Unmarshal(body.Content, &risks))
			require.Len(t, risks, 1)
			mu.Lock()
			calls++
			mu.Unlock()
			return nil
		}}
		server := &Server{projectDatabase: db, onlineClient: remote}

		resp, err := server.UploadRiskToOnlineBatch(context.Background(), &ypb.UploadRiskToOnlineBatchRequest{
			ToOnlineWhere: &ypb.UploadRiskToOnlineRequest{Token: "test-token"},
		})
		require.NoError(t, err)
		assert.Equal(t, 2, calls)
		assert.Equal(t, int64(2), resp.GetSuccessCount())
		assert.Equal(t, int64(0), resp.GetFailedCount())

		for _, hash := range []string{first.Hash, second.Hash} {
			var stored schema.Risk
			require.NoError(t, db.Where("hash = ?", hash).First(&stored).Error)
			assert.True(t, stored.UploadOnline)
		}
	})

	t.Run("single oversized risk is skipped", func(t *testing.T) {
		db := newOnlineTestDB(t, &schema.Risk{})
		huge := &schema.Risk{Hash: "huge", Title: strings.Repeat("a", onlineUploadBodyMaxBytes)}
		small := &schema.Risk{Hash: "small", Title: "small"}
		require.NoError(t, db.Create(huge).Error)
		require.NoError(t, db.Create(small).Error)

		calls := 0
		remote := &stubOnlineService{upload: func(ctx context.Context, token string, raw []byte, url string) error {
			calls++
			var body yaklib.QueryUploadRiskOnlineRequest
			require.NoError(t, json.Unmarshal(raw, &body))
			assert.NotContains(t, string(body.Content), huge.Hash)
			return nil
		}}
		server := &Server{projectDatabase: db, onlineClient: remote}

		resp, err := server.UploadRiskToOnlineBatch(context.Background(), &ypb.UploadRiskToOnlineBatchRequest{
			ToOnlineWhere: &ypb.UploadRiskToOnlineRequest{Token: "test-token"},
		})
		require.NoError(t, err)
		assert.Equal(t, 1, calls)
		assert.Equal(t, int64(1), resp.GetSuccessCount())
		assert.Equal(t, int64(1), resp.GetFailedCount())

		var skipped, uploaded schema.Risk
		require.NoError(t, db.Where("hash = ?", huge.Hash).First(&skipped).Error)
		assert.False(t, skipped.UploadOnline)
		require.NoError(t, db.Where("hash = ?", small.Hash).First(&uploaded).Error)
		assert.True(t, uploaded.UploadOnline)
	})

	t.Run("token expiry stops the rest", func(t *testing.T) {
		db := newOnlineTestDB(t, &schema.Risk{})
		var risks []*schema.Risk
		for i := 0; i < 3; i++ {
			risk := &schema.Risk{Hash: fmt.Sprintf("token-%02d", i), Title: "token"}
			require.NoError(t, db.Create(risk).Error)
			risks = append(risks, risk)
		}

		var mu sync.Mutex
		var calls int
		var successHash string
		remote := &stubOnlineService{upload: func(ctx context.Context, token string, raw []byte, url string) error {
			var body yaklib.QueryUploadRiskOnlineRequest
			require.NoError(t, json.Unmarshal(raw, &body))
			var uploaded []schema.Risk
			require.NoError(t, json.Unmarshal(body.Content, &uploaded))
			require.Len(t, uploaded, 1)

			mu.Lock()
			calls++
			n := calls
			if n == 1 {
				successHash = uploaded[0].Hash
			}
			mu.Unlock()
			if n == 1 {
				return nil
			}
			return utils.Errorf("token过期")
		}}
		server := &Server{projectDatabase: db, onlineClient: remote}

		resp, err := server.UploadRiskToOnlineBatch(context.Background(), &ypb.UploadRiskToOnlineBatchRequest{
			ToOnlineWhere: &ypb.UploadRiskToOnlineRequest{Token: "test-token"},
		})
		require.Error(t, err)
		assert.Nil(t, resp)
		assert.Contains(t, err.Error(), "token过期")
		assert.NotContains(t, err.Error(), "success")
		assert.NotContains(t, err.Error(), "failed")
		mu.Lock()
		require.NotEmpty(t, successHash)
		assert.GreaterOrEqual(t, calls, 2)
		mu.Unlock()

		for _, risk := range risks {
			var stored schema.Risk
			require.NoError(t, db.Where("hash = ?", risk.Hash).First(&stored).Error)
			if risk.Hash == successHash {
				assert.True(t, stored.UploadOnline)
			} else {
				assert.False(t, stored.UploadOnline)
			}
		}
	})
}
