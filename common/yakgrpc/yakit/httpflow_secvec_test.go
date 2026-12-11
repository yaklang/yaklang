package yakit

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/secvectag"
)

// newSecvecTestDB opens an isolated sqlite project DB for the auto-tag tests.
func newSecvecTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "project.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.HTTPFlow{}).Error)
	return db
}

func secvecSQLiFlow() *schema.HTTPFlow {
	flow := &schema.HTTPFlow{
		Url:         "http://a.com/api/user?id=1%20union%20select%20username,password%20from%20users--",
		Path:        "/api/user",
		Method:      "GET",
		SourceType:  schema.HTTPFlow_SourceType_MITM,
		HiddenIndex: "secvec-sqli-flow",
		RemoteAddr:  "10.0.0.5:54321",
		Duration:    int64(11 * 1e6),
	}
	flow.SetRequest("GET /api/user?id=1%20union%20select%20username,password%20from%20users-- HTTP/1.1\r\nHost: a.com\r\n\r\n")
	flow.SetResponse("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n[]")
	return flow
}

func secvecCmdEchoFlow() *schema.HTTPFlow {
	flow := &schema.HTTPFlow{
		Url:         "http://a.com/ping",
		Path:        "/ping",
		Method:      "POST",
		SourceType:  schema.HTTPFlow_SourceType_MITM,
		HiddenIndex: "secvec-cmdi-flow",
		RemoteAddr:  "10.0.0.5:54322",
	}
	flow.SetRequest("POST /ping HTTP/1.1\r\nHost: a.com\r\nContent-Type: application/x-www-form-urlencoded\r\n\r\nhost=127.0.0.1;cat+/etc/passwd")
	flow.SetResponse("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\n\r\nroot:x:0:0:root:/root:/bin/bash\nuid=0(root) gid=0(root)")
	return flow
}

func secvecBenignFlow() *schema.HTTPFlow {
	flow := &schema.HTTPFlow{
		Url:         "http://shop.example.com/api/v1/products?page=2&size=20",
		Path:        "/api/v1/products",
		Method:      "GET",
		SourceType:  schema.HTTPFlow_SourceType_MITM,
		HiddenIndex: "secvec-benign-flow",
		RemoteAddr:  "10.0.0.6:44444",
	}
	flow.SetRequest("GET /api/v1/products?page=2&size=20 HTTP/1.1\r\nHost: shop.example.com\r\nAccept: application/json\r\n\r\n")
	flow.SetResponse("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n{\"items\":[{\"id\":1,\"name\":\"widget\"}],\"total\":1}")
	return flow
}

func assertFlowTagsContain(t *testing.T, flow *schema.HTTPFlow, want ...string) {
	t.Helper()
	tags := strings.Split(flow.Tags, "|")
	for _, w := range want {
		found := false
		for _, tag := range tags {
			if tag == w {
				found = true
				break
			}
		}
		require.Truef(t, found, "expected tag %q in %q", w, flow.Tags)
	}
}

func assertNoSecvecTags(t *testing.T, flow *schema.HTTPFlow) {
	t.Helper()
	require.NotContains(t, flow.Tags, secvectag.TagPrefix, "unexpected secvec tags: %q", flow.Tags)
}

// TestHTTPFlowSecvecAutoTag_DisabledByDefault is the regression guard: the
// automatic hook must not touch Tags / Hash unless it is explicitly enabled.
func TestHTTPFlowSecvecAutoTag_DisabledByDefault(t *testing.T) {
	DisableHTTPFlowSecvecAutoTag()
	t.Cleanup(DisableHTTPFlowSecvecAutoTag)
	require.False(t, HTTPFlowSecvecAutoTagEnabled())

	db := newSecvecTestDB(t)
	flow := secvecSQLiFlow()
	require.NoError(t, InsertHTTPFlow(db, flow))
	require.NotZero(t, flow.ID)
	assertNoSecvecTags(t, flow)

	// The stored hash must remain the historical tag-free hash.
	expected := &schema.HTTPFlow{}
	*expected = *flow
	expected.Tags = ""
	require.Equal(t, expected.CalcHash(), flow.Hash)

	stored, err := GetHTTPFlow(db, int64(flow.ID))
	require.NoError(t, err)
	assertNoSecvecTags(t, stored)
}

// TestHTTPFlowSecvecAutoTag_EnabledEndToEnd verifies that a real SQLi traffic
// row is tagged before insert and that the tags survive a DB round trip.
func TestHTTPFlowSecvecAutoTag_EnabledEndToEnd(t *testing.T) {
	require.NoError(t, EnableHTTPFlowSecvecAutoTag())
	t.Cleanup(DisableHTTPFlowSecvecAutoTag)
	require.True(t, HTTPFlowSecvecAutoTagEnabled())

	db := newSecvecTestDB(t)
	flow := secvecSQLiFlow()
	require.NoError(t, InsertHTTPFlow(db, flow))
	require.NotZero(t, flow.ID)

	assertFlowTagsContain(t, flow, "secvec:sqli", "secvec:CWE-89", "secvec:T4")

	stored, err := GetHTTPFlow(db, int64(flow.ID))
	require.NoError(t, err)
	assertFlowTagsContain(t, stored, "secvec:sqli", "secvec:CWE-89", "secvec:T4")
	// Hash is recomputed by BeforeSave, so the persisted hash must include tags.
	require.Equal(t, stored.CalcHash(), stored.Hash)
	require.Equal(t, flow.Hash, stored.Hash)
}

// TestHTTPFlowSecvecAutoTag_ResponseSignals covers the stream-recorder style
// SaveHTTPFlow path where the full response body is only available on save.
func TestHTTPFlowSecvecAutoTag_ResponseSignals(t *testing.T) {
	require.NoError(t, EnableHTTPFlowSecvecAutoTag())
	t.Cleanup(DisableHTTPFlowSecvecAutoTag)

	db := newSecvecTestDB(t)
	flow := secvecCmdEchoFlow()
	require.NoError(t, InsertHTTPFlow(db, flow))
	assertFlowTagsContain(t, flow, "secvec:cmdi", "secvec:resp:cmd-echo", "secvec:tfc:exploit-succeeded")

	finalizeFlow := secvecCmdEchoFlow()
	finalizeFlow.ID = flow.ID
	finalizeFlow.HiddenIndex = flow.HiddenIndex
	require.NoError(t, SaveHTTPFlow(db, finalizeFlow))
	assertFlowTagsContain(t, finalizeFlow, "secvec:resp:cmd-echo")

	stored, err := GetHTTPFlow(db, int64(flow.ID))
	require.NoError(t, err)
	assertFlowTagsContain(t, stored, "secvec:resp:cmd-echo")
}

// TestHTTPFlowSecvecAutoTag_AsyncExPathTagsBeforeDispatch verifies the MITM
// mirror path: InsertHTTPFlowEx may dispatch the write to the async DB writer,
// so the hook must tag on the caller goroutine (before dispatch) and must not
// double tag when the writer persists the row.
func TestHTTPFlowSecvecAutoTag_AsyncExPathTagsBeforeDispatch(t *testing.T) {
	db := bindHTTPFlowInsertTestProject(t)
	previousSync := consts.GLOBAL_DB_SAVE_SYNC.IsSet()
	consts.GLOBAL_DB_SAVE_SYNC.SetTo(false)
	t.Cleanup(func() { consts.GLOBAL_DB_SAVE_SYNC.SetTo(previousSync) })

	require.NoError(t, EnableHTTPFlowSecvecAutoTag())
	t.Cleanup(DisableHTTPFlowSecvecAutoTag)

	flow := secvecSQLiFlow()
	flow.HiddenIndex = "secvec-async-flow"
	finished := make(chan struct{}, 1)
	require.NoError(t, InsertHTTPFlowEx(flow, false, func() { close(finished) }))

	// Tags are already applied synchronously, before the async writer runs.
	assertFlowTagsContain(t, flow, "secvec:sqli", "secvec:CWE-89")

	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for asynchronous HTTPFlow persistence")
	}

	require.Equal(t, 1, strings.Count(flow.Tags, "secvec:sqli"), "tags must not be duplicated: %q", flow.Tags)
	stored, err := GetHTTPFlow(db, int64(flow.ID))
	require.NoError(t, err)
	assertFlowTagsContain(t, stored, "secvec:sqli")
	require.Equal(t, 1, strings.Count(stored.Tags, "secvec:sqli"))
}

// TestHTTPFlowSecvecAutoTag_BenignTrafficStaysClean is the false-positive guard.
func TestHTTPFlowSecvecAutoTag_BenignTrafficStaysClean(t *testing.T) {
	require.NoError(t, EnableHTTPFlowSecvecAutoTag())
	t.Cleanup(DisableHTTPFlowSecvecAutoTag)

	db := newSecvecTestDB(t)

	benign := secvecBenignFlow()
	require.NoError(t, InsertHTTPFlow(db, benign))
	assertNoSecvecTags(t, benign)
	require.Empty(t, benign.Tags)

	stored, err := GetHTTPFlow(db, int64(benign.ID))
	require.NoError(t, err)
	assertNoSecvecTags(t, stored)
}

// TestHTTPFlowSecvecAutoTag_KeepsUserTags verifies user/plugin tags are kept and
// that secvec tags are appended without dropping or reordering them.
func TestHTTPFlowSecvecAutoTag_KeepsUserTags(t *testing.T) {
	require.NoError(t, EnableHTTPFlowSecvecAutoTag())
	t.Cleanup(DisableHTTPFlowSecvecAutoTag)

	db := newSecvecTestDB(t)
	flow := secvecSQLiFlow()
	flow.AddTag("user-tag", "plugin-tag")
	require.NoError(t, InsertHTTPFlow(db, flow))

	assertFlowTagsContain(t, flow, "user-tag", "plugin-tag", "secvec:sqli")
	require.True(t, strings.HasPrefix(flow.Tags, "user-tag|plugin-tag"), "user tags must stay first: %q", flow.Tags)
}

// TestHTTPFlowSecvecAutoTag_CreateOrUpdatePath covers the upsert persistence path.
func TestHTTPFlowSecvecAutoTag_CreateOrUpdatePath(t *testing.T) {
	require.NoError(t, EnableHTTPFlowSecvecAutoTag())
	t.Cleanup(DisableHTTPFlowSecvecAutoTag)

	db := newSecvecTestDB(t)
	flow := secvecSQLiFlow()
	require.NoError(t, CreateOrUpdateHTTPFlow(db, flow.CalcHash(), flow))
	assertFlowTagsContain(t, flow, "secvec:sqli")

	stored, err := GetHTTPFlow(db, int64(flow.ID))
	require.NoError(t, err)
	assertFlowTagsContain(t, stored, "secvec:sqli")
}

// TestUpdateHTTPFlowTagsWithSecvec covers the asynchronous alternative: tag an
// already persisted flow and update only its tags column.
func TestUpdateHTTPFlowTagsWithSecvec(t *testing.T) {
	DisableHTTPFlowSecvecAutoTag()
	t.Cleanup(DisableHTTPFlowSecvecAutoTag)

	db := newSecvecTestDB(t)
	flow := secvecCmdEchoFlow()
	require.NoError(t, InsertHTTPFlow(db, flow))
	require.NotZero(t, flow.ID)
	assertNoSecvecTags(t, flow)

	res, err := updateHTTPFlowTagsWithSecvec(db, flow)
	require.NoError(t, err)
	require.True(t, res.IsAttack)
	require.Contains(t, res.Tags, "secvec:resp:cmd-echo")

	stored, err := GetHTTPFlow(db, int64(flow.ID))
	require.NoError(t, err)
	assertFlowTagsContain(t, stored, "secvec:resp:cmd-echo")
	require.Equal(t, stored.CalcHash(), stored.Hash)
}

// TestApplySecvecTagsToHTTPFlow covers the explicit in-memory entry point that
// Yak scripts / analysis jobs can call regardless of the global switch.
func TestApplySecvecTagsToHTTPFlow(t *testing.T) {
	DisableHTTPFlowSecvecAutoTag()
	t.Cleanup(DisableHTTPFlowSecvecAutoTag)

	flow := secvecSQLiFlow()
	res, err := ApplySecvecTagsToHTTPFlow(flow)
	require.NoError(t, err)
	require.True(t, res.IsAttack)
	assertFlowTagsContain(t, flow, "secvec:sqli", "secvec:CWE-89")

	res, err = ApplySecvecTagsToHTTPFlow(nil)
	require.NoError(t, err)
	require.True(t, res.Skipped)
}

// TestHTTPFlowSecvecAutoTag_EnvSwitch documents the one-key environment switch.
func TestHTTPFlowSecvecAutoTag_EnvSwitch(t *testing.T) {
	// Fresh state: clear the explicit override and the one-shot env guard.
	secvecAutoTagExplicit.Store(false)
	secvecAutoTagEnabled.Store(false)
	secvecAutoTagEnvOnce = sync.Once{}
	t.Cleanup(func() {
		DisableHTTPFlowSecvecAutoTag()
		secvecAutoTagEnabled.Store(false)
	})

	t.Setenv(SecvecAutoTagEnvName, "1")
	require.True(t, HTTPFlowSecvecAutoTagEnabled())

	tagger, ok := CurrentSecvecTagger()
	require.True(t, ok)
	require.NotNil(t, tagger)
	require.Equal(t, secvectag.ModeBalanced, tagger.Config().Mode)

	// Disabling explicitly must win over a still-set env variable.
	DisableHTTPFlowSecvecAutoTag()
	require.False(t, HTTPFlowSecvecAutoTagEnabled())
}
