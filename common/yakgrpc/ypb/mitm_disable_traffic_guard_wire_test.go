package ypb_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func encodePlainBoolField(field protowire.Number, value bool) []byte {
	payload := protowire.AppendTag(nil, field, protowire.VarintType)
	return protowire.AppendVarint(payload, protowire.EncodeBool(value))
}

// TestMITMTrafficGuardUpdateWireContract pins the field numbers used by the
// startup DisableTrafficGuard value and the explicit UpdateDisableTrafficGuard
// trigger. Runtime updates use the trigger flag instead of relying on field
// presence, so an unrelated stream command that carries DisableTrafficGuard
// cannot accidentally toggle TrafficGuard.
func TestMITMTrafficGuardUpdateWireContract(t *testing.T) {
	tests := []struct {
		name        string
		valueField  int32
		updateField int32
		newMessage  func(disable, update bool) proto.Message
		value       func(proto.Message) bool
		update      func(proto.Message) bool
	}{
		{
			name:        "MITMRequest",
			valueField:  69,
			updateField: 71,
			newMessage: func(disable, update bool) proto.Message {
				return &ypb.MITMRequest{DisableTrafficGuard: disable, UpdateDisableTrafficGuard: update}
			},
			value:  func(m proto.Message) bool { return m.(*ypb.MITMRequest).GetDisableTrafficGuard() },
			update: func(m proto.Message) bool { return m.(*ypb.MITMRequest).GetUpdateDisableTrafficGuard() },
		},
		{
			name:        "MITMV2Request",
			valueField:  58,
			updateField: 61,
			newMessage: func(disable, update bool) proto.Message {
				return &ypb.MITMV2Request{DisableTrafficGuard: disable, UpdateDisableTrafficGuard: update}
			},
			value:  func(m proto.Message) bool { return m.(*ypb.MITMV2Request).GetDisableTrafficGuard() },
			update: func(m proto.Message) bool { return m.(*ypb.MITMV2Request).GetUpdateDisableTrafficGuard() },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			descriptor := tt.newMessage(false, false).ProtoReflect().Descriptor()
			valueField := descriptor.Fields().ByName("DisableTrafficGuard")
			require.NotNil(t, valueField, "%s.DisableTrafficGuard must exist", tt.name)
			require.EqualValues(t, tt.valueField, valueField.Number())
			require.False(t, valueField.HasOptionalKeyword(), "runtime updates must use the explicit trigger field")

			updateField := descriptor.Fields().ByName("UpdateDisableTrafficGuard")
			require.NotNil(t, updateField, "%s.UpdateDisableTrafficGuard must exist", tt.name)
			require.EqualValues(t, tt.updateField, updateField.Number())

			// Without the trigger, a false value is omitted and the message stays empty.
			encoded, err := proto.Marshal(tt.newMessage(false, false))
			require.NoError(t, err)
			require.Empty(t, encoded)

			for _, tc := range []struct {
				name    string
				disable bool
				wire    []byte
			}{
				{
					name:    "update_false",
					disable: false,
					wire:    encodePlainBoolField(protowire.Number(tt.updateField), true),
				},
				{
					name:    "update_true",
					disable: true,
					wire: append(
						encodePlainBoolField(protowire.Number(tt.valueField), true),
						encodePlainBoolField(protowire.Number(tt.updateField), true)...,
					),
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					msg := tt.newMessage(tc.disable, true)
					require.Equal(t, tc.disable, tt.value(msg))
					require.True(t, tt.update(msg))

					encoded, err := proto.Marshal(msg)
					require.NoError(t, err)
					require.Equal(t, tc.wire, encoded)

					decoded := tt.newMessage(false, false)
					require.NoError(t, proto.Unmarshal(tc.wire, decoded))
					require.Equal(t, tc.disable, tt.value(decoded))
					require.True(t, tt.update(decoded))
				})
			}
		})
	}
}
