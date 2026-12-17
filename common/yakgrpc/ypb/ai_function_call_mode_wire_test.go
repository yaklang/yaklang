package ypb_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// encodeOptionalBoolField builds a wire payload containing exactly one optional
// bool field so the test pins the protobuf field number rather than relying on
// generated struct tags alone.
func encodeOptionalBoolField(field protowire.Number, value bool) []byte {
	payload := protowire.AppendTag(nil, field, protowire.VarintType)
	return protowire.AppendVarint(payload, protowire.EncodeBool(value))
}

func TestAIStartParamsEnableFunctionCallModeWireContract(t *testing.T) {
	const field = 60
	descriptor := (&ypb.AIStartParams{}).ProtoReflect().Descriptor().Fields().ByName("EnableFunctionCallMode")
	require.NotNil(t, descriptor, "AIStartParams.EnableFunctionCallMode must exist")
	require.EqualValues(t, field, descriptor.Number())
	require.True(t, descriptor.HasOptionalKeyword(), "the session protocol override must preserve the unset state")

	for _, tc := range []struct {
		name  string
		value *bool
		wire  []byte
	}{
		{name: "unset", value: nil, wire: []byte{}},
		{name: "false", value: proto.Bool(false), wire: encodeOptionalBoolField(field, false)},
		{name: "true", value: proto.Bool(true), wire: encodeOptionalBoolField(field, true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decoded := &ypb.AIStartParams{}
			require.NoError(t, proto.Unmarshal(tc.wire, decoded))
			require.Equal(t, tc.value != nil, decoded.EnableFunctionCallMode != nil)
			if tc.value != nil {
				require.Equal(t, *tc.value, decoded.GetEnableFunctionCallMode())
			}

			encoded, err := proto.Marshal(&ypb.AIStartParams{EnableFunctionCallMode: tc.value})
			require.NoError(t, err)
			require.Equal(t, tc.wire, encoded)
		})
	}
}
