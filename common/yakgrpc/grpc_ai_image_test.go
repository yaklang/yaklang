package yakgrpc

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aimedia"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/sessionruntime"
	"github.com/yaklang/yaklang/common/ai/aid/reactservice"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type imageReadTestRuntime struct {
	sessionruntime.ReActSessionRuntime
	workdir string
}

func (r imageReadTestRuntime) ImageWorkDirForSession(string) string { return r.workdir }

func TestReadAIImageSessionIsolationRecoveryAndVariants(t *testing.T) {
	ctx := context.Background()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AIAgentRuntime{}).Error)
	workdir := t.TempDir()
	for _, session := range []string{"session-a", "session-b"} {
		require.NoError(t, db.Create(&schema.AIAgentRuntime{Uuid: session, PersistentSession: session, WorkDir: workdir}).Error)
	}
	require.NoError(t, db.Create(&schema.AIAgentRuntime{Uuid: "session-a-new-workdir", PersistentSession: "session-a", WorkDir: t.TempDir()}).Error)
	require.NoError(t, db.Create(&schema.AIAgentRuntime{Uuid: "session-a-reconnected", PersistentSession: "session-a"}).Error)
	store, err := aimedia.OpenCatalog(aicommon.ImageCatalogDirectory(workdir, "session-a"))
	require.NoError(t, err)
	require.NoError(t, store.BindOwner("session-a"))
	var raw bytes.Buffer
	require.NoError(t, png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 800, 600))))
	img, err := aimedia.FromBytes(ctx, raw.Bytes(), "image/png")
	require.NoError(t, err)
	o, err := store.Register(ctx, "capture", img)
	require.NoError(t, err)
	server := &Server{projectDatabase: db}
	thumb, err := server.ReadAIImage(ctx, &ypb.AIImageRequest{SessionID: "session-a", ImageID: o.ID})
	require.NoError(t, err)
	require.Equal(t, int64(480), thumb.Width)
	_, err = os.Stat(filepath.Join(store.Root(), "derived"))
	require.NoError(t, err, "thumbnail delivery must use the content-addressed derived cache")
	original, err := server.ReadAIImage(ctx, &ypb.AIImageRequest{SessionID: "session-a", ImageID: o.ID, Variant: "original"})
	require.NoError(t, err)
	require.Equal(t, raw.Bytes(), original.Data)
	model, err := server.ReadAIImage(ctx, &ypb.AIImageRequest{SessionID: "session-a", ImageID: o.ID, Variant: "model"})
	require.NoError(t, err)
	require.Equal(t, int64(800), model.Width)
	_, err = server.ReadAIImage(ctx, &ypb.AIImageRequest{SessionID: "session-b", ImageID: o.ID, Scope: "session-a"})
	require.ErrorContains(t, err, "owned")
	_, err = server.ReadAIImage(ctx, &ypb.AIImageRequest{SessionID: "session-b", ImageID: o.ID})
	require.ErrorContains(t, err, "not visible")
	child, err := store.Fork(ctx, aicommon.ImageCatalogDirectory(workdir, "child-scope"))
	require.NoError(t, err)
	_, err = server.ReadAIImage(ctx, &ypb.AIImageRequest{SessionID: "session-a", Scope: "child-scope", ImageID: o.ID})
	require.ErrorContains(t, err, "not visible")
	require.NoError(t, child.BindOwner("session-a"))
	_, err = server.ReadAIImage(ctx, &ypb.AIImageRequest{SessionID: "session-a", Scope: "child-scope", ImageID: o.ID})
	require.NoError(t, err)

	for _, source := range []string{"live", "recorded"} {
		t.Run("unreadable "+source+" catalog", func(t *testing.T) {
			newDir := t.TempDir()
			indexDir := aicommon.ImageCatalogDirectory(newDir, "session-a")
			require.NoError(t, os.MkdirAll(indexDir, 0700))
			indexFile := filepath.Join(indexDir, "index.json")
			require.NoError(t, os.WriteFile(indexFile, []byte("{"), 0600))

			reader := &Server{projectDatabase: db}
			if source == "live" {
				reader.reActService = reactservice.New(reader.GetProjectDatabase, reactservice.WithRuntime(imageReadTestRuntime{workdir: newDir}))
			} else {
				require.NoError(t, db.Create(&schema.AIAgentRuntime{Uuid: "newest", PersistentSession: "session-a", WorkDir: newDir}).Error)
			}
			req := &ypb.AIImageRequest{SessionID: "session-a", ImageID: o.ID, Variant: "original"}
			recovered, err := reader.ReadAIImage(ctx, req)
			require.NoError(t, err)
			require.Equal(t, raw.Bytes(), recovered.Data)

			_, err = reader.ReadAIImage(ctx, &ypb.AIImageRequest{SessionID: "session-a", ImageID: "missing"})
			require.ErrorContains(t, err, "invalid image resource index")
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			_, err = reader.ReadAIImage(cancelled, req)
			require.ErrorIs(t, err, context.Canceled)

			require.NoError(t, os.Remove(indexFile))
			foreign, err := aimedia.OpenCatalog(indexDir)
			require.NoError(t, err)
			require.NoError(t, foreign.BindOwner("session-b"))
			_, err = reader.ReadAIImage(ctx, req)
			require.ErrorContains(t, err, "different session")
		})
	}

	require.NoError(t, os.Remove(o.Image.Path))
	_, err = server.ReadAIImage(ctx, &ypb.AIImageRequest{SessionID: "session-a", ImageID: o.ID})
	require.Error(t, err, "a cached thumbnail must not hide a missing original")
	_, err = server.ReadAIImage(ctx, &ypb.AIImageRequest{SessionID: "session-a", ImageID: o.ID, Variant: "original"})
	require.Error(t, err)
}
