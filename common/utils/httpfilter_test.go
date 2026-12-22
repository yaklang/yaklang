package utils

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIncludeExcludeCheckerUsesCompiledRegexp(t *testing.T) {
	includes := []string{`^https://api\.example\.com/.*`}
	excludes := []string{`\.(png|jpg)$`}

	assert.True(t, IncludeExcludeChecker(includes, excludes, "https://api.example.com/users"))
	assert.False(t, IncludeExcludeChecker(includes, excludes, "https://api.example.com/logo.png"))
	assert.False(t, IncludeExcludeChecker(includes, excludes, "https://other.example.com/users"))
	assert.True(t, IncludeExcludeChecker(nil, excludes, "https://other.example.com/users"))
	// Invalid expressions keep the historical non-match behavior.
	assert.True(t, IncludeExcludeChecker(nil, []string{"["}, "https://other.example.com/users"))
	assert.False(t, IncludeExcludeChecker([]string{"["}, nil, "https://api.example.com/users"))
}

func TestHTTPPacketFilterPrecompiledConditions(t *testing.T) {
	filter := NewHTTPPacketFilter()
	filter.SetAllowForRequestPath(`^/api/v[0-9]+/`)
	filter.SetRejectForRequestHeader("X-Debug", `^1$`)
	filter.SetRejectForResponseHeader("Content-Type", `image/`)

	allowedReq := &http.Request{
		Method:     http.MethodGet,
		RequestURI: "/api/v1/users",
		Header:     http.Header{},
	}
	assert.True(t, filter.IsAllowed(allowedReq, nil))

	rejectedPath := &http.Request{
		Method:     http.MethodGet,
		RequestURI: "/static/app.js",
		Header:     http.Header{},
	}
	assert.False(t, filter.IsAllowed(rejectedPath, nil))

	rejectedHeaderReq := &http.Request{
		Method:     http.MethodGet,
		RequestURI: "/api/v1/users",
		Header:     http.Header{"X-Debug": []string{"1"}},
	}
	assert.False(t, filter.IsAllowed(rejectedHeaderReq, nil))

	allowedReq.Header = http.Header{}
	rsp := &http.Response{Header: http.Header{"Content-Type": []string{"image/png"}}}
	assert.False(t, filter.IsAllowed(allowedReq, rsp))

	okRsp := &http.Response{Header: http.Header{"Content-Type": []string{"application/json"}}}
	assert.True(t, filter.IsAllowed(allowedReq, okRsp))
}

func TestHTTPPacketFilterInvalidRegexp(t *testing.T) {
	filter := NewHTTPPacketFilter()
	filter.SetAllowForRequestPath("[")
	req := &http.Request{RequestURI: "/anything", Header: http.Header{}}
	assert.False(t, filter.IsAllowed(req, nil))

	rejectFilter := NewHTTPPacketFilter()
	rejectFilter.SetRejectForRequestPath("[")
	assert.True(t, rejectFilter.IsAllowed(req, nil))
}
