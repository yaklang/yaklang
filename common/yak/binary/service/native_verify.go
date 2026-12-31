package service

import (
	"context"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
	"github.com/yaklang/yaklang/common/yak/reify"
)

// nativeVerify maps reify.VerifyAddress into the unified report envelope.
func nativeVerify(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	report := schema.New("verify")
	report.Backend = schema.BackendYaklangReify
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	fillPacking(ctx, report, artifact)
	verification, err := reify.VerifyAddress(ctx, artifact, o.LineAddress)
	if err != nil {
		return report, mapBackendError(err)
	}
	result := &schema.Verification{
		Address: verification.Address,
		OK:      verification.OK,
		Status:  verification.Status,
		Checks:  make([]schema.VerifyCheck, 0, len(verification.Checks)),
	}
	for _, check := range verification.Checks {
		result.Checks = append(result.Checks, schema.VerifyCheck{
			Name: check.Name, OK: check.OK, Status: check.Status,
			Required: check.Required, Detail: check.Detail,
		})
	}
	report.Verification = result
	return report, nil
}
