package yakgrpc

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestServer_FixUploadPacket(t *testing.T) {
	client := newTestRPCClient(t, &Server{})
	for _, tc := range []struct {
		name, filePart, want string
		incomplete           bool
	}{
		{"file", "\nContent-Type: text/plain\n\nfile contents\n", "file contents", false},
		{"empty file", "\n\n\n", "", false},
		{"missing header separator", "\n", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "POST /upload HTTP/1.1\nHost: example.test\nContent-Length: 9999\n" +
				"Content-Type: multipart/form-data; boundary=test-boundary\n\n" +
				"--test-boundary\nContent-Disposition: form-data; name=\"file\"; filename=\"sample.txt\"" + tc.filePart +
				"--test-boundary\nContent-Disposition: form-data; name=\"submit\"\n\n上传\n--test-boundary--\n"
			rsp, err := client.FixUploadPacket(context.Background(), &ypb.FixUploadPacketRequest{Request: []byte(raw)})
			require.NoError(t, err)
			fixed := rsp.GetRequest()
			req, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(fixed)))
			require.NoError(t, err)
			defer req.Body.Close()
			_, body, ok := bytes.Cut(fixed, []byte("\r\n\r\n"))
			require.True(t, ok)
			require.EqualValues(t, len(body), req.ContentLength)
			if tc.incomplete {
				// This part has no header terminator. Framing repair must still preserve the trailing form field.
				require.Contains(t, string(body), `name="file"; filename="sample.txt"`)
				require.Contains(t, string(body), `name="submit"`)
				require.Contains(t, string(body), "上传")
				return
			}
			require.NoError(t, req.ParseMultipartForm(4096))
			file, header, err := req.FormFile("file")
			require.NoError(t, err)
			defer file.Close()
			content, err := io.ReadAll(file)
			require.NoError(t, err)
			require.Equal(t, "sample.txt", header.Filename)
			require.Equal(t, tc.want, string(content))
			require.Equal(t, "上传", req.FormValue("submit"))
		})
	}
}
