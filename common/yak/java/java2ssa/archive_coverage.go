package java2ssa

import (
	"fmt"
	"os"
	"path"
	"strings"

	javaclassparser "github.com/yaklang/javajive/classparser"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// archiveCoverageFS records the decompile outcome of each class the Java
// frontend reads. The plain JarFS read returns only source, so a fallback
// comment would look like a successful class; this wrapper keeps the status
// while serving the same bytes to the frontend.
type archiveCoverageFS struct {
	fi.FileSystem
	jar      *javaclassparser.JarFS
	coverage *ssaconfig.InputCoverageCollector
}

func (f *archiveCoverageFS) ReadFile(name string) ([]byte, error) {
	member, ok := coverageClassMember(name)
	if !ok {
		return f.FileSystem.ReadFile(name)
	}
	if strings.HasSuffix(strings.ToLower(name), ".java") {
		// A sources jar can carry real .java entries. Only map a virtual
		// .java name back to a class when that class exists in the archive.
		if _, err := f.jar.Stat(member); err != nil {
			return f.FileSystem.ReadFile(name)
		}
	}
	if path.Base(strings.TrimSuffix(strings.ToLower(member), ".class")) == "module-info" {
		// A module descriptor is not code to scan. Return not-exist so the
		// prepare pass skips it instead of compiling an empty source unit.
		f.coverage.RecordExcluded(member)
		return nil, os.ErrNotExist
	}
	outcome, err := f.jar.ReadClassOutcome(member)
	if err != nil {
		f.coverage.RecordFailed(member, member+": "+err.Error())
		return nil, err
	}
	switch outcome.Status {
	case javaclassparser.ClassDecompileFallback:
		reason := coverageFallbackReason(member, outcome)
		f.coverage.RecordFailed(member, reason)
		// The source is only a diagnostic comment. Returning it would count an
		// empty class as scanned, so fail the read and keep it out of the program.
		return nil, fmt.Errorf("%s", reason)
	case javaclassparser.ClassDecompilePartial:
		f.coverage.RecordDegraded(member, coverageDegradedReason(member, outcome))
	default:
		f.coverage.RecordScanned(member)
	}
	return outcome.Source, nil
}

// coverageClassMember maps a virtual .java name back to the class entry the jar
// reader owns. Non-class entries are left to the wrapped filesystem.
func coverageClassMember(name string) (string, bool) {
	switch {
	case strings.HasSuffix(strings.ToLower(name), ".java"):
		return name[:len(name)-len(".java")] + ".class", true
	case strings.HasSuffix(strings.ToLower(name), ".class"):
		return name, true
	default:
		return "", false
	}
}

func coverageFallbackReason(member string, outcome javaclassparser.ClassDecompileOutcome) string {
	detail := coverageDiagnostic(outcome)
	if detail == "" {
		detail = "decompiler returned a fallback comment"
	}
	return member + ": " + detail
}

func coverageDegradedReason(member string, outcome javaclassparser.ClassDecompileOutcome) string {
	detail := coverageDiagnostic(outcome)
	if detail == "" {
		if len(outcome.StubMethods) > 0 {
			detail = fmt.Sprintf("%d stub methods", len(outcome.StubMethods))
		} else {
			detail = "partial decompile"
		}
	}
	return member + ": decompiled partially: " + detail
}

func coverageDiagnostic(outcome javaclassparser.ClassDecompileOutcome) string {
	parts := make([]string, 0, len(outcome.Diagnostics))
	for _, diagnostic := range outcome.Diagnostics {
		switch {
		case diagnostic.Code == "":
			parts = append(parts, diagnostic.Message)
		case strings.HasPrefix(diagnostic.Message, diagnostic.Code+":"):
			parts = append(parts, diagnostic.Message)
		default:
			parts = append(parts, diagnostic.Code+": "+diagnostic.Message)
		}
	}
	return strings.Join(parts, "; ")
}
