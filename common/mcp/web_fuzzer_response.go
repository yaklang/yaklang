package mcp

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func getWebFuzzerResponseOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription("Inspect one persisted response without resending. First obtain responseId from query_web_fuzzer_execution_result. Returns extractedResults (Key/Value), matchedByMatcher, matcherMarkFail, hitColor, discard, ok and reason. packet selects the saved request or response, or none for metadata only. Packet bytes are paginated, including large responses stored in engine files. Encoding is utf8 for valid text or base64 for binary chunks. Follow nextOffset for the same taskId, responseId and packet. Missing records/files fail explicitly. Matcher hits are evidence of configured conditions, not a general claim of application success."),
		mcp.WithNumber("taskId", mcp.Required(), mcp.Min(1), mcp.Description("Task ID in the current project.")),
		mcp.WithNumber("responseId", mcp.Required(), mcp.Min(1), mcp.Description("Stored responseId belonging to this task, returned by the paginated result query.")),
		mcp.WithString("packet", mcp.Enum("response", "request", "none"), mcp.Default("response"), mcp.Description("Choose which stored packet to read, or none for matcher/extractor details only.")),
		mcp.WithNumber("offset", mcp.Min(0), mcp.Default(0), mcp.Description("Byte offset into the chosen packet, not a character offset.")),
		mcp.WithNumber("limitBytes", mcp.Min(1), mcp.Max(65536), mcp.Default(16384), mcp.Description("Maximum bytes in this page; 1-65536, default 16384.")),
	}
}

func handleGetWebFuzzerResponse(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := struct {
			TaskID, ResponseID, Offset int64
			Packet                     string
			LimitBytes                 *int
		}{}
		if err := decodeWebFuzzerArguments(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		limit := 16384
		if args.LimitBytes != nil {
			limit = *args.LimitBytes
		}
		if args.Packet == "" {
			args.Packet = "response"
		}
		if args.TaskID < 1 || args.ResponseID < 1 || args.Offset < 0 || limit < 1 || limit > 65536 {
			return nil, fmt.Errorf("invalid response ID or byte page")
		}
		if args.Packet != "request" && args.Packet != "response" && args.Packet != "none" {
			return nil, fmt.Errorf("packet must be request, response or none")
		}
		db := s.getProjectDatabase()
		if db == nil {
			return nil, fmt.Errorf("project database unavailable")
		}
		var stored schema.WebFuzzerResponse
		if err := db.Where("id = ? AND web_fuzzer_task_id = ?", args.ResponseID, args.TaskID).First(&stored).Error; err != nil {
			return nil, fmt.Errorf("response %d in task %d: %w", args.ResponseID, args.TaskID, err)
		}
		response, err := stored.ToGRPCModel()
		if err != nil {
			return nil, err
		}
		extracted := response.ExtractedResults
		if extracted == nil {
			extracted = []*ypb.KVPair{}
		}
		result := map[string]any{
			"taskId": args.TaskID, "responseId": args.ResponseID, "ok": response.Ok, "reason": response.Reason,
			"url": response.Url, "statusCode": response.StatusCode, "durationMs": response.TotalDurationMs,
			"extractedResults": extracted, "matchedByMatcher": response.MatchedByMatcher,
			"matcherMarkFail": response.MatcherMarkFail, "hitColor": response.HitColor, "discard": response.Discard,
		}
		if args.Packet != "none" {
			chunk, total, err := webFuzzerPacketPage(response, args.Packet, args.Offset, limit)
			if err != nil {
				return nil, err
			}
			encoding, data := "utf8", string(chunk)
			if !utf8.Valid(chunk) {
				encoding, data = "base64", base64.StdEncoding.EncodeToString(chunk)
			}
			result["packet"], result["data"], result["encoding"] = args.Packet, data, encoding
			result["offset"], result["totalBytes"], result["returnedBytes"] = args.Offset, total, len(chunk)
			if next := args.Offset + int64(len(chunk)); next < total {
				result["nextOffset"] = next
			}
		}
		return NewCommonCallToolResult(result)
	}
}

func webFuzzerPacketPage(response *ypb.FuzzerResponse, packet string, offset int64, limit int) ([]byte, int64, error) {
	if packet == "response" && response.IsTooLargeResponse && response.TooLargeResponseBodyFile != "" {
		// Read only this page from the engine's recorded spill files. Paths are never accepted from the caller.
		var files []*os.File
		defer func() {
			for _, file := range files {
				_ = file.Close()
			}
		}()
		var sizes []int64
		var total int64
		for _, path := range []string{response.TooLargeResponseHeaderFile, response.TooLargeResponseBodyFile} {
			file, err := os.Open(path)
			if err != nil {
				return nil, 0, fmt.Errorf("stored response packet file unavailable: %w", err)
			}
			files = append(files, file)
			info, err := file.Stat()
			if err != nil {
				return nil, 0, err
			}
			sizes = append(sizes, info.Size())
			total += info.Size()
		}
		if offset > total {
			return nil, 0, fmt.Errorf("offset exceeds packet size %d", total)
		}
		chunk := make([]byte, min(int64(limit), total-offset))
		written := 0
		for i, file := range files {
			if offset >= sizes[i] {
				offset -= sizes[i]
				continue
			}
			count := int(min(int64(len(chunk)-written), sizes[i]-offset))
			if n, err := file.ReadAt(chunk[written:written+count], offset); err != nil || n != count {
				return nil, 0, fmt.Errorf("stored packet changed while reading: %w", io.ErrUnexpectedEOF)
			}
			written += count
			offset = 0
			if written == len(chunk) {
				break
			}
		}
		return chunk, total, nil
	}
	data := response.ResponseRaw
	if packet == "request" {
		data = response.RequestRaw
	}
	total := int64(len(data))
	if offset > total {
		return nil, 0, fmt.Errorf("offset exceeds packet size %d", total)
	}
	return data[offset:min(total, offset+int64(limit))], total, nil
}
